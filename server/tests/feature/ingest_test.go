package feature_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
	"app/spanley"
)

func setupIngest(t *testing.T, with ...laraveltest.Option) (*laraveltest.Client, *models.Organization, models.Device) {
	t.Helper()
	client := tests.New(t, with...)
	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(client.Context(), &user, "Ingest Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	dev := client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.UserID = &user.ID
	})
	return client, org, dev
}

func ingest(t *testing.T, client *laraveltest.Client, org *models.Organization, dev models.Device, sessions ...spanley.IngestSessionInput) spanley.IngestBatchResult {
	t.Helper()
	ctx := client.Context()
	res, err := spanley.IngestBatch(ctx, spanley.NewTraceStore("s3", false), services.From(ctx).Pricing, org, &dev,
		spanley.IngestBatchRequest{Sessions: sessions})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

type sessionTotals struct {
	EventCount    int64
	ToolCallCount int64
	InputTokens   int64
	OutputTokens  int64
	RawBytes      int64
	Cost          float64
}

// totalsOf returns a session's stored rollup and the same totals recounted from its events and its daily rollups.
func totalsOf(t *testing.T, client *laraveltest.Client, externalID string) (stored, events, daily sessionTotals) {
	t.Helper()
	ctx := client.Context()
	stored, err := db.SelectOne[sessionTotals](ctx, `
		select event_count, tool_call_count, input_tokens, output_tokens, raw_bytes, estimated_cost_usd::float8 as cost
		from trace_sessions where external_session_id = ?`, externalID)
	if err != nil {
		t.Fatal(err)
	}
	events, err = db.SelectOne[sessionTotals](ctx, `
		select count(*) as event_count, coalesce(sum(e.tool_calls), 0) as tool_call_count,
			coalesce(sum(e.input_tokens), 0) as input_tokens, coalesce(sum(e.output_tokens), 0) as output_tokens,
			coalesce(sum(e.raw_bytes), 0) as raw_bytes, coalesce(sum(e.cost_usd), 0)::float8 as cost
		from trace_events e join trace_sessions s on s.id = e.trace_session_id
		where s.external_session_id = ?`, externalID)
	if err != nil {
		t.Fatal(err)
	}
	daily, err = db.SelectOne[sessionTotals](ctx, `
		select coalesce(sum(r.events), 0) as event_count, coalesce(sum(r.tool_calls), 0) as tool_call_count,
			coalesce(sum(r.input_tokens), 0) as input_tokens, coalesce(sum(r.output_tokens), 0) as output_tokens,
			coalesce(sum(r.raw_bytes), 0) as raw_bytes, coalesce(sum(r.cost_usd), 0)::float8 as cost
		from trace_daily_rollups r join trace_sessions s on s.id = r.trace_session_id
		where s.external_session_id = ?`, externalID)
	if err != nil {
		t.Fatal(err)
	}
	return stored, events, daily
}

func assertTotals(t *testing.T, client *laraveltest.Client, externalID string, want sessionTotals) {
	t.Helper()
	stored, events, daily := totalsOf(t, client, externalID)
	for name, got := range map[string]sessionTotals{"session": stored, "events": events, "daily rollups": daily} {
		if got.EventCount != want.EventCount || got.ToolCallCount != want.ToolCallCount ||
			got.InputTokens != want.InputTokens || got.OutputTokens != want.OutputTokens ||
			got.RawBytes != want.RawBytes || math.Abs(got.Cost-want.Cost) > 1e-6 {
			t.Fatalf("%s totals = %+v, want %+v", name, got, want)
		}
	}
}

func TestReSentEventsThatChangedAreUpdatedInPlace(t *testing.T) {
	client, org, dev := setupIngest(t)

	message := func(output int64, tools int, payload string) spanley.IngestSessionInput {
		return spanley.IngestSessionInput{
			AgentType:         models.AgentOpenCode,
			ExternalSessionID: "streaming",
			SourcePath:        "/tmp/opencode.db",
			Events: []spanley.IngestEventInput{
				{EventKey: "oc:user", EventType: "user_message", ContentPreview: "Fix the build", RawPayload: json.RawMessage(`{"role":"user"}`)},
				{EventKey: "oc:reply", EventType: "assistant_message", Model: "claude-opus-5-5", OutputTokens: output,
					ToolCalls: tools, RawPayload: json.RawMessage(payload)},
			},
		}
	}

	// OpenCode stores a reply while it is still streaming...
	first := message(1_000, 0, `{"role":"assistant"}`)
	res := ingest(t, client, org, dev, first)
	if res.EventsInserted != 2 || res.EventsUpdated != 0 {
		t.Fatalf("first batch = %+v", res)
	}
	assertTotals(t, client, "streaming", sessionTotals{EventCount: 2, OutputTokens: 1_000, RawBytes: 35, Cost: 0.02})

	// ...and the client sends it again once it has finished.
	final := message(50_000, 2, `{"role":"assistant","done":true}`)
	res = ingest(t, client, org, dev, final)
	if res.EventsInserted != 0 || res.EventsUpdated != 1 || res.EventsSkipped != 1 {
		t.Fatalf("re-sent batch = %+v", res)
	}
	assertTotals(t, client, "streaming", sessionTotals{EventCount: 2, ToolCallCount: 2, OutputTokens: 50_000, RawBytes: 47, Cost: 1})
	client.AssertDatabaseHas("trace_events", db.Values{"event_key": "oc:reply", "output_tokens": 50_000, "tool_calls": 2})

	// The same copy again changes nothing.
	res = ingest(t, client, org, dev, final)
	if res.EventsUpdated != 0 || res.EventsSkipped != 2 {
		t.Fatalf("identical batch = %+v", res)
	}
	assertTotals(t, client, "streaming", sessionTotals{EventCount: 2, ToolCallCount: 2, OutputTokens: 50_000, RawBytes: 47, Cost: 1})

	client.AssertDatabaseHas("devices", db.Values{"id": dev.ID, "total_sessions": 1, "total_events": 2, "total_bytes": 47})
}

func TestAPausedDeviceIsToldToHoldItsEvents(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(client.Context(), &user, "Paused Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	token := "spanley_dev_paused-device-token"
	client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.Status = "paused"
		d.TokenPrefix = token[:16]
		d.TokenHash = spanley.HashToken(token)
	})

	client.WithToken(token).
		PostJSON("/api/v1/ingest/batch", map[string]any{"sessions": []map[string]any{{
			"agent_type":          "claude_code",
			"external_session_id": "held",
			"source_path":         "/tmp/held.jsonl",
			"events":              []map[string]any{{"event_key": "off:0", "raw_payload": map[string]any{}}},
		}}}).
		AssertStatus(http.StatusLocked).
		AssertJSONPath("status", "paused")
	client.AssertDatabaseCount("trace_sessions", 0)
	client.AssertDatabaseCount("trace_events", 0)
}

func TestOverlongFieldsAreCutInsteadOfFailingTheBatch(t *testing.T) {
	client, org, dev := setupIngest(t)

	longID := strings.Repeat("s", 300)
	res := ingest(t, client, org, dev,
		spanley.IngestSessionInput{
			AgentType:         models.AgentClaudeCode,
			ExternalSessionID: longID,
			Title:             strings.Repeat("t", 1_000),
			SourcePath:        "/tmp/long.jsonl",
			GitBranch:         strings.Repeat("b", 400),
			ModelName:         strings.Repeat("m", 300),
			Events: []spanley.IngestEventInput{{
				EventKey:   strings.Repeat("k", 400),
				EventType:  "tool_use",
				ToolName:   strings.Repeat("x", 300),
				Model:      strings.Repeat("é", 300),
				RawPayload: json.RawMessage(`{}`),
			}},
		},
		// Two long ids that share their first 255 characters stay two sessions.
		spanley.IngestSessionInput{AgentType: models.AgentClaudeCode, ExternalSessionID: longID + "-other", SourcePath: "/tmp/other.jsonl"},
	)
	if res.EventsInserted != 1 || res.SessionsUpserted != 2 {
		t.Fatalf("result = %+v", res)
	}
	client.AssertDatabaseCount("trace_sessions", 2)

	sessions, err := model.Query[models.TraceSession]().OrderBy("id").Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sessions {
		for _, v := range []string{s.ExternalSessionID, deref(s.Title), deref(s.GitBranch), deref(s.ModelName)} {
			if n := utf8.RuneCountInString(v); n > 255 {
				t.Fatalf("stored %d characters in a 255-character column", n)
			}
		}
	}

	// The same long id finds the same session again.
	res = ingest(t, client, org, dev, spanley.IngestSessionInput{AgentType: models.AgentClaudeCode, ExternalSessionID: longID,
		SourcePath: "/tmp/long.jsonl", Events: []spanley.IngestEventInput{{EventKey: strings.Repeat("k", 400), EventType: "tool_use",
			ToolName: strings.Repeat("x", 300), Model: strings.Repeat("é", 300), RawPayload: json.RawMessage(`{}`)}}})
	if res.EventsSkipped != 1 {
		t.Fatalf("re-sent result = %+v", res)
	}
	client.AssertDatabaseCount("trace_sessions", 2)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestDashboardsCountFromTheDailyRollups(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(client.Context(), &user, "Rollup Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	dev := client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.UserID = &user.ID
	})
	now := time.Now().UTC()
	ingest(t, client, org, dev, spanley.IngestSessionInput{
		AgentType: models.AgentClaudeCode, ExternalSessionID: "rolled", SourcePath: "/tmp/r.jsonl", ModelName: "claude-opus-5-5",
		Events: []spanley.IngestEventInput{
			{EventKey: "off:0", EventType: "user_message", OccurredAt: &now, RawPayload: json.RawMessage(`{}`)},
			{EventKey: "off:1", EventType: "tool_use", ToolName: "Bash", Model: "claude-opus-5-5", OutputTokens: 1_000_000, OccurredAt: &now, RawPayload: json.RawMessage(`{}`)},
		},
	})

	page := client.ActingAs(&user).Get("/analytics?days=7&by=model").AssertOK().AssertInertia("Analytics/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Equals("summary.current.events", 2).
				Count("breakdown.rows", 1).
				First("breakdown.rows", func(m *webtest.JSON) { m.Equals("key", "claude-opus-5-5").Equals("sessions", 1).Etc() }).
				Etc()
		})
	page.LoadDeferredProps().AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("tokenMix", 7).
			Equals("tokenMix.6.output_tokens", 1_000_000).
			First("storage", func(s *webtest.JSON) { s.Equals("event_count", 2).Etc() }).
			Etc()
	})
	client.ActingAs(&user).Get("/dashboard").AssertOK().AssertInertia("Dashboard")
	client.ActingAs(&user).Get("/settings").AssertOK()
}

// The client gzips its uploads; the body must be decompressed before the router parses it as JSON.
func TestGzippedIngestBodiesAreAccepted(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(client.Context(), &user, "Gzip Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	token := "spanley_dev_gzipped-device-token"
	client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.TokenPrefix = token[:16]
		d.TokenHash = spanley.HashToken(token)
	})

	raw, _ := json.Marshal(map[string]any{"sessions": []map[string]any{{
		"agent_type":          "claude_code",
		"external_session_id": "zipped",
		"source_path":         "/tmp/zipped.jsonl",
		"events":              []map[string]any{{"event_key": "off:0", "event_type": "user_message", "raw_payload": map[string]any{"text": "hello"}}},
	}}})
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write(raw)
	_ = gz.Close()

	client.WithToken(token).WithHeader("Content-Encoding", "gzip").
		PostBody("/api/v1/ingest/batch", "application/json", buf.Bytes()).
		AssertOK().
		AssertJSONPath("events_inserted", float64(1))
	client.AssertDatabaseCount("trace_events", 1)

	client.WithToken(token).WithHeader("Content-Encoding", "gzip").
		PostBody("/api/v1/ingest/batch", "application/json", []byte("not gzip")).
		AssertStatus(http.StatusBadRequest)
}

func TestTwoDevicesCannotOverwriteEachOthersEvents(t *testing.T) {
	client, org, first := setupIngest(t)
	second := client.Create(factories.Device, func(d *models.Device) { d.OrganizationID = org.ID })
	s := exampleSession()
	ingest(t, client, org, first, s)
	s.Events[0].RawPayload = json.RawMessage(`{"text":"other machine"}`)
	got := ingest(t, client, org, second, s)
	if got.EventsUpdated != 0 || got.EventsInserted != 1 {
		t.Fatalf("cross-device update: %+v", got)
	}
	client.AssertDatabaseCount("trace_sessions", 2)
	if got = ingest(t, client, org, first, exampleSession()); got.EventsSkipped != 1 {
		t.Errorf("original event changed: %+v", got)
	}
}
