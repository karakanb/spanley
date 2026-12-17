package feature

import (
	"math"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
	"app/spanley"
)

const testCatalogue = `{
	"anthropic": {"models": {
		"claude-opus-5-5": {"cost": {"input": 4, "output": 20, "cache_read": 0.2, "cache_write": 5}},
		"claude-haiku-5-5": {"cost": {"input": 0.1, "output": 0.5, "cache_read": 0.01, "cache_write": 0.125,
			"tiers": [{"input": 0.5, "output": 2.5, "cache_read": 0.05, "cache_write": 0.625, "tier": {"type": "context", "size": 100000}}]}}
	}},
	"reseller": {"models": {
		"claude-opus-5-5": {"cost": {"input": 9, "output": 99}},
		"gemini-4-carbon": {"cost": {"input": 4, "output": 20, "cache_read": 0.2}}
	}},
	"opencode": {"models": {"big-pickle": {"cost": {"input": 0, "output": 0}}}},
	"deepseek": {"models": {"deepseek-v4.1-flash": {"cost": {"input": 0.12, "output": 0.48}}}}
}`

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestCatalogueMatchesHowAgentsNameModels(t *testing.T) {
	c, err := spanley.ParseCatalogue([]byte(testCatalogue))
	if err != nil {
		t.Fatal(err)
	}

	// The model's own lab sets the list price, not a reseller.
	if got := c.Cost("claude-opus-5-5", 1_000_000, 1_000_000, 1_000_000, 1_000_000); !near(got, 4+20+0.2+5) {
		t.Fatalf("opus cost = %v", got)
	}
	// Antigravity appends the effort level; OpenCode prefixes the provider.
	if got := c.Cost("gemini-4-carbon-high", 0, 1_000_000, 0, 0); !near(got, 20) {
		t.Fatalf("effort suffix cost = %v", got)
	}
	if got := c.Cost("deepseek/deepseek-v4.1-flash", 1_000_000, 0, 0, 0); !near(got, 0.12) {
		t.Fatalf("provider prefix cost = %v", got)
	}
	if _, ok := c.Lookup("deepseek/deepseek-v4.1-flash:free"); !ok {
		t.Fatal("expected a :free model to be priced (at zero)")
	}
	if got := c.Cost("deepseek/deepseek-v4.1-flash:free", 1_000_000, 1_000_000, 0, 0); got != 0 {
		t.Fatalf("free model cost = %v", got)
	}
	// A prompt over 100K tokens pays Haiku's long-context rates.
	if got := c.Cost("claude-haiku-5-5", 50_000, 0, 50_001, 0); !near(got, (50_000*0.5+50_001*0.05)/1_000_000) {
		t.Fatalf("long-context cost = %v", got)
	}
	if got := c.Cost("claude-haiku-5-5", 50_000, 0, 50_000, 0); !near(got, (50_000*0.1+50_000*0.01)/1_000_000) {
		t.Fatalf("short-context cost = %v", got)
	}
	if _, ok := c.Lookup("gemini-antigravity"); ok {
		t.Fatal("expected an unknown model to be unpriced")
	}
}

func TestIngestPricesEachEventAndRepricingFollowsTheCatalogue(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk())
	ctx := client.Context()

	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(ctx, &user, "Pricing Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	dev := client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.UserID = &user.ID
	})

	store := spanley.NewTraceStore("s3", false)
	_, err = spanley.IngestBatch(ctx, store, services.From(ctx).Pricing, org, &dev, spanley.IngestBatchRequest{
		Sessions: []spanley.IngestSessionInput{{
			AgentType:         models.AgentClaudeCode,
			ExternalSessionID: "priced",
			SourcePath:        "/tmp/priced.jsonl",
			ModelName:         "claude-opus-5-5",
			Events: []spanley.IngestEventInput{
				{EventKey: "off:0", EventType: "assistant_message", Model: "claude-opus-5-5", OutputTokens: 1_000_000, RawPayload: []byte(`{}`)},
				{EventKey: "off:1", EventType: "assistant_message", Model: "claude-haiku-5-5", OutputTokens: 1_000_000, RawPayload: []byte(`{}`)},
				{EventKey: "off:2", EventType: "assistant_message", Model: "mystery-model", OutputTokens: 1_000_000, RawPayload: []byte(`{}`)},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The bundled models.dev snapshot prices Opus 5.5 output at $20 and Haiku 5.5 at $0.50 per million.
	client.AssertDatabaseHas("trace_events", db.Values{"event_key": "off:0", "cost_usd": 20})
	client.AssertDatabaseHas("trace_events", db.Values{"event_key": "off:1", "cost_usd": 0.5})
	client.AssertDatabaseHas("trace_events", db.Values{"event_key": "off:2", "cost_usd": 0})
	client.AssertDatabaseHas("trace_sessions", db.Values{"external_session_id": "priced", "estimated_cost_usd": 20.5})

	// A fresh catalogue from models.dev re-prices what is already stored.
	httpclienttest.New(client).Respond("models.dev/api.json", httpclienttest.Text(
		`{"anthropic": {"models": {"claude-opus-5-5": {"cost": {"input": 4, "output": 10}}, "claude-haiku-5-5": {"cost": {"input": 1, "output": 1}}}},
		  "lab": {"models": {"mystery-model": {"name": "Mystery", "cost": {"input": 1, "output": 3}}}}}`))
	if err := (jobs.SyncModelPricing{}).Handle(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("trace_events", db.Values{"event_key": "off:0", "cost_usd": 10})
	client.AssertDatabaseHas("trace_events", db.Values{"event_key": "off:2", "cost_usd": 3})
	session, err := model.Query[models.TraceSession]().WhereEq("external_session_id", "priced").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := session.EstimatedCostUSD.Float64(); !near(got, 14) {
		t.Fatalf("session cost after re-pricing = %v, want 14", got)
	}
	client.Disk("local").AssertExists(spanley.PricingCachePath)

	// The next hourly run fetches the same prices again and leaves stored costs alone.
	if res, err := spanley.SyncPricing(ctx, services.From(ctx).Pricing, 0, false); err != nil || res != nil {
		t.Fatalf("expected no re-pricing, got %+v, %v", res, err)
	}
}

func TestModelPricingSyncIsScheduledHourly(t *testing.T) {
	client := tests.New(t)
	client.Command("schedule:list").AssertSuccessful().AssertOutputContains("SyncModelPricing")
}

func TestRepricingRewritesOnlyEventsWhoseModelsPriceChanged(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk())
	ctx := client.Context()

	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(ctx, &user, "Diff Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	dev := client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.UserID = &user.ID
	})
	pricing := services.From(ctx).Pricing
	store := spanley.NewTraceStore("s3", false)
	_, err = spanley.IngestBatch(ctx, store, pricing, org, &dev, spanley.IngestBatchRequest{
		Sessions: []spanley.IngestSessionInput{
			{AgentType: models.AgentClaudeCode, ExternalSessionID: "opus", SourcePath: "/tmp/a.jsonl", Events: []spanley.IngestEventInput{
				{EventKey: "off:0", Model: "claude-opus-5-5", OutputTokens: 1_000_000, RawPayload: []byte(`{}`)},
			}},
			{AgentType: models.AgentClaudeCode, ExternalSessionID: "haiku", SourcePath: "/tmp/b.jsonl", Events: []spanley.IngestEventInput{
				{EventKey: "off:0", Model: "claude-haiku-5-5", OutputTokens: 1_000_000, RawPayload: []byte(`{}`)},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The hourly sync first prices with what models.dev serves; an hour later, only Opus's price has changed.
	catalogue := func(opusOutput string) httpclienttest.Response {
		return httpclienttest.Text(`{"anthropic": {"models": {"claude-opus-5-5": {"cost": {"input": 4, "output": ` + opusOutput + `}},
			"claude-haiku-5-5": {"cost": {"input": 0.1, "output": 0.5}}}}}`)
	}
	httpclienttest.New(client).Respond("models.dev/api.json", httpclienttest.NewSequence(catalogue("20"), catalogue("10")))
	if _, err := spanley.SyncPricing(ctx, pricing, 0, false); err != nil {
		t.Fatal(err)
	}

	// A physical row moves (its ctid changes) whenever it is rewritten.
	location := func(model string) string {
		loc, err := db.SelectOne[string](ctx, "select ctid::text from trace_events where model = ?", model)
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	haikuAt, opusAt := location("claude-haiku-5-5"), location("claude-opus-5-5")

	res, err := spanley.SyncPricing(ctx, pricing, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Models) != 1 || res.Models[0] != "claude-opus-5-5" || res.Events != 1 {
		t.Fatalf("re-pricing = %+v, want only Opus's one event", res)
	}
	if location("claude-haiku-5-5") != haikuAt {
		t.Fatal("re-pricing rewrote an event whose price did not change")
	}
	if location("claude-opus-5-5") == opusAt {
		t.Fatal("re-pricing left Opus's event alone")
	}
	client.AssertDatabaseHas("trace_sessions", db.Values{"external_session_id": "opus", "estimated_cost_usd": 10})
	client.AssertDatabaseHas("trace_sessions", db.Values{"external_session_id": "haiku", "estimated_cost_usd": 0.5})
	cost, err := db.SelectOne[float64](ctx, "select sum(cost_usd)::float8 from trace_daily_rollups")
	if err != nil || !near(cost, 10.5) {
		t.Fatalf("daily rollup cost = %v, %v; want 10.5", cost, err)
	}
}
