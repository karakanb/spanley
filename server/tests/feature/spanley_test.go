package feature_test

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
	"app/spanley"
)

func TestHealthAndVersionEndpoints(t *testing.T) {
	client := tests.New(t)

	client.GetJSON("/api/v1/health").
		AssertStatus(http.StatusOK).
		AssertJSONPath("status", "ok").
		AssertJSONPath("service", "spanley")
}

func TestRegistrationCreatesOrganizationAndAuthenticates(t *testing.T) {
	client := tests.New(t)

	client.Post("/register", url.Values{
		"name":                  {"Ada Lovelace"},
		"email":                 {"ada@example.com"},
		"password":              {"supersecret123"},
		"password_confirmation": {"supersecret123"},
		"organization_name":     {"Analytical Engines"},
	}).AssertRedirect("/dashboard")

	client.AssertDatabaseHas("users", db.Values{
		"email": "ada@example.com",
	})
	client.AssertDatabaseHas("organizations", db.Values{
		"name": "Analytical Engines",
	})
}

func TestMDMEnrollmentAndIncrementalIdempotentIngestion(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(ctx, &user, "Spanley Corp", nil)
	if err != nil {
		t.Fatal(err)
	}

	rawEnroll, prefix, hash, err := spanley.GenerateToken(spanley.PrefixEnrollmentToken)
	if err != nil {
		t.Fatal(err)
	}
	enr := models.EnrollmentToken{
		OrganizationID:  org.ID,
		CreatedByUserID: &user.ID,
		Name:            "Jamf MDM Rollout",
		TokenPrefix:     prefix,
		TokenHash:       hash,
		Scopes:          db.NewJSON(models.AllDeviceScopes()),
	}
	if err := model.Create(ctx, &enr); err != nil {
		t.Fatal(err)
	}

	// Enroll employee laptop via MDM token with matching git_email.
	resp := client.PostJSON("/api/v1/enroll", map[string]any{
		"enrollment_token": rawEnroll,
		"hostname":         "ada-mbp.local",
		"os":               "darwin",
		"arch":             "arm64",
		"os_username":      "ada",
		"git_email":        user.Email,
		"daemon_version":   "0.1.0",
	}).AssertStatus(http.StatusCreated)

	var enrolled struct {
		DeviceToken string `json:"device_token"`
		DeviceID    int64  `json:"device_id"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &enrolled); err != nil {
		t.Fatal(err)
	}
	if enrolled.DeviceToken == "" || enrolled.DeviceID == 0 {
		t.Fatalf("expected device token and id, got %+v", enrolled)
	}

	// The reported email is metadata, not proof of ownership.
	client.AssertDatabaseHas("devices", db.Values{
		"id":              enrolled.DeviceID,
		"organization_id": org.ID,
		"user_id":         nil,
		"git_email":       user.Email,
	})

	// Send first incremental trace batch.
	batch := map[string]any{
		"sessions": []map[string]any{
			{
				"agent_type":          "claude_code",
				"external_session_id": "sess-001",
				"title":               "Build incremental trace collector",
				"source_path":         "/Users/ada/.claude/projects/spanley/sess-001.jsonl",
				"working_directory":   "/Users/ada/code/spanley",
				"project_name":        "spanley",
				"git_branch":          "main",
				"model_name":          "claude-sonnet-4-6",
				"events": []map[string]any{
					{
						"event_key":       "off:0",
						"sequence":        1,
						"event_type":      "user_message",
						"role":            "user",
						"content_preview": "Implement incremental byte-offset reading",
						"source_offset":   0,
						"raw_payload":     map[string]any{"type": "user", "text": "Implement incremental byte-offset reading"},
					},
					{
						"event_key":       "off:256",
						"sequence":        2,
						"event_type":      "tool_use",
						"role":            "assistant",
						"model":           "claude-sonnet-4-6",
						"tool_name":       "Edit",
						"content_preview": "Edited collector/claude_code.go",
						"input_tokens":    10000,
						"output_tokens":   500,
						"source_offset":   256,
						"raw_payload":     map[string]any{"type": "assistant", "tool": "Edit"},
					},
					{
						"event_key":     "off:512",
						"sequence":      3,
						"event_type":    "assistant_message",
						"role":          "assistant",
						"tool_calls":    3,
						"source_offset": 512,
						"raw_payload":   map[string]any{"type": "assistant", "content": []string{"tool", "tool", "tool"}},
					},
				},
			},
		},
	}

	client.WithToken(enrolled.DeviceToken).
		PostJSON("/api/v1/ingest/batch", batch).
		AssertStatus(http.StatusOK).
		AssertJSONPath("events_inserted", float64(3)).
		AssertJSONPath("events_skipped", float64(0))

	// Replay same batch -> must be idempotent (0 inserted, 3 skipped).
	client.WithToken(enrolled.DeviceToken).
		PostJSON("/api/v1/ingest/batch", batch).
		AssertStatus(http.StatusOK).
		AssertJSONPath("events_inserted", float64(0)).
		AssertJSONPath("events_skipped", float64(3))

	client.AssertDatabaseCount("trace_sessions", 1)
	client.AssertDatabaseCount("trace_events", 3)
	// One tool_use event, plus a message that reports three tool calls.
	client.AssertDatabaseHas("trace_sessions", db.Values{"external_session_id": "sess-001", "tool_call_count": 4})

	// Verify session export works in all 4 formats.
	sess, err := model.Query[models.TraceSession]().WhereEq("external_session_id", "sess-001").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"json", "jsonl", "md", "csv"} {
		client.ActingAs(&user).
			Get(fmt.Sprintf("/sessions/%d/export?format=%s", sess.ID, format)).
			AssertStatus(http.StatusOK)
	}
}

func TestSingleCommandDeviceAuthFlowAndRemoteCommands(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(ctx, &user, "Device Flow Org", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Step 1: CLI starts device authorization flow.
	startResp := client.PostJSON("/api/v1/auth/device/start", map[string]any{
		"hostname":       "dev-laptop.local",
		"os":             "darwin",
		"arch":           "arm64",
		"os_username":    "dev",
		"daemon_version": "0.1.0",
		"scopes":         []string{"ingest:write", "config:read", "command:exec"},
	}).AssertStatus(http.StatusCreated)

	var started struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
	}
	if err := json.Unmarshal([]byte(startResp.Body), &started); err != nil {
		t.Fatal(err)
	}

	// Step 2: Polling before approval returns 202 pending.
	client.PostJSON("/api/v1/auth/device/poll", map[string]any{
		"device_code": started.DeviceCode,
	}).AssertStatus(http.StatusAccepted)

	// Step 3: Logged-in employee approves code in browser.
	client.ActingAs(&user).Post("/device", url.Values{
		"user_code":       {started.UserCode},
		"organization_id": {fmt.Sprintf("%d", org.ID)},
		"decision":        {"approve"},
	}).AssertRedirect("/devices")

	// Step 4: CLI polls and receives its scoped device token once.
	pollResp := client.PostJSON("/api/v1/auth/device/poll", map[string]any{
		"device_code": started.DeviceCode,
	}).AssertStatus(http.StatusOK)

	var approved struct {
		DeviceToken string `json:"device_token"`
		DeviceID    int64  `json:"device_id"`
	}
	if err := json.Unmarshal([]byte(pollResp.Body), &approved); err != nil {
		t.Fatal(err)
	}
	if approved.DeviceToken == "" {
		t.Fatal("expected approved device token")
	}

	// Step 5: Re-polling must fail with 409 Conflict (one-time handoff burned).
	client.PostJSON("/api/v1/auth/device/poll", map[string]any{
		"device_code": started.DeviceCode,
	}).AssertStatus(http.StatusConflict)

	// Step 6: Admin issues a scoped remote diagnostics command to this device.
	client.ActingAs(&user).Post(fmt.Sprintf("/devices/%d/commands", approved.DeviceID), url.Values{
		"command_type": {"diagnostics"},
	}).AssertStatus(http.StatusOK)

	// Step 7: Daemon heartbeat receives pending command.
	hbResp := client.WithToken(approved.DeviceToken).
		PostJSON("/api/v1/devices/heartbeat", map[string]any{
			"daemon_version": "0.1.0",
		}).AssertStatus(http.StatusOK)

	var hb struct {
		PendingCommands []struct {
			ID          int64  `json:"id"`
			CommandType string `json:"command_type"`
		} `json:"pending_commands"`
	}
	if err := json.Unmarshal([]byte(hbResp.Body), &hb); err != nil {
		t.Fatal(err)
	}
	if len(hb.PendingCommands) != 1 || hb.PendingCommands[0].CommandType != "diagnostics" {
		t.Fatalf("expected 1 diagnostics command, got %+v", hb.PendingCommands)
	}

	// Step 8: Daemon reports command execution output.
	client.WithToken(approved.DeviceToken).
		PostJSON(fmt.Sprintf("/api/v1/devices/commands/%d/result", hb.PendingCommands[0].ID), map[string]any{
			"status":    "completed",
			"output":    "all 5 collectors healthy",
			"exit_code": 0,
		}).AssertStatus(http.StatusOK)

	client.AssertDatabaseHas("device_commands", db.Values{
		"id":     hb.PendingCommands[0].ID,
		"status": "completed",
	})
}

func TestMultiTenantIsolationAndS3StorageMigration(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	userA := client.Create(factories.User)
	orgA, _ := spanley.CreateOrganizationForUser(ctx, &userA, "Org Alpha", nil)

	userB := client.Create(factories.User)
	_, _ = spanley.CreateOrganizationForUser(ctx, &userB, "Org Beta", nil)

	devA := client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = orgA.ID
		d.UserID = &userA.ID
	})

	store := spanley.NewTraceStore("s3", false)
	_, err := spanley.IngestBatch(ctx, store, services.From(ctx).Pricing, orgA, &devA, spanley.IngestBatchRequest{
		Sessions: []spanley.IngestSessionInput{
			{
				AgentType:         models.AgentCodex,
				ExternalSessionID: "alpha-secret-session",
				Title:             "Secret Alpha Trace",
				SourcePath:        "/home/a/.codex/sessions/secret.jsonl",
				Events: []spanley.IngestEventInput{
					{
						EventKey:       "k1",
						Sequence:       1,
						EventType:      "user_message",
						Role:           "user",
						ContentPreview: "Confidential prompt",
						RawPayload:     json.RawMessage(`{"secret":"alpha"}`),
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	sess, err := model.Query[models.TraceSession]().WhereEq("external_session_id", "alpha-secret-session").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Cross-tenant user B must get 404 (not 200 and not leaking existence).
	client.ActingAs(&userB).Get(fmt.Sprintf("/sessions/%d", sess.ID)).AssertStatus(http.StatusNotFound)

	// Switch org A to S3 driver and queue background migration of existing DB payloads.
	queued := queuetest.New(client)
	client.ActingAs(&userA).Patch("/settings/storage", url.Values{
		"trace_storage_driver": {"s3"},
	}).AssertStatus(http.StatusOK)

	client.ActingAs(&userA).Post("/settings/storage/migrate-s3", url.Values{}).AssertStatus(http.StatusOK)
	queued.AssertPushed(func(job queuetest.Job[jobs.OffloadOrganization]) bool {
		return job.Job.OrganizationID == orgA.ID
	})

	// Event stays inline until the background worker executes OffloadOrganization.
	evBefore, err := model.Query[models.TraceEvent]().WhereEq("trace_session_id", sess.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if evBefore.StorageDriver != models.StorageDriverDatabase {
		t.Fatalf("expected HTTP request to queue offload asynchronously, got driver=%s", evBefore.StorageDriver)
	}

	queuetest.Attempt(t, ctx, jobs.OffloadOrganization{OrganizationID: orgA.ID}).AssertSucceeded()

	ev, err := model.Query[models.TraceEvent]().WhereEq("trace_session_id", sess.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ev.StorageDriver != models.StorageDriverS3 || ev.StorageKey == nil || *ev.StorageKey == "" {
		t.Fatalf("expected event migrated to S3 storage key, got driver=%s key=%v", ev.StorageDriver, ev.StorageKey)
	}

	// Verify transparent payload load still works after migration!
	loaded, err := store.LoadPayload(ctx, &ev)
	if err != nil {
		t.Fatalf("LoadPayload after migration failed: %v", err)
	}
	var parsed map[string]string
	if err := json.Unmarshal(loaded, &parsed); err != nil || parsed["secret"] != "alpha" {
		t.Fatalf("expected original raw JSON payload with secret=alpha, got %s", string(loaded))
	}
}

func TestTeamInvitationsAndGoogleWorkspaceSync(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	admin := client.Create(factories.User)
	org, _ := spanley.CreateOrganizationForUser(ctx, &admin, "GSuite Corp", nil)

	// Create invitation.
	client.ActingAs(&admin).Post("/team/invitations", url.Values{
		"emails": {"newdev@gsuitecorp.dev"},
		"role":   {"member"},
	}).AssertStatus(http.StatusOK)

	inv, err := model.Query[models.OrganizationInvitation]().
		WhereEq("organization_id", org.ID).
		WhereEq("email", "newdev@gsuitecorp.dev").
		First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// A new account must prove mailbox ownership independently of the link.
	services.From(ctx).MailConfigured = true
	emails := mailtest.New(client)
	client.Post(fmt.Sprintf("/invitations/%s/code", inv.Token), url.Values{}).AssertOK()
	if len(emails.Emails()) != 1 {
		t.Fatal("expected verification email")
	}
	_, code, _ := strings.Cut(emails.Emails()[0].Text, "\n\n")
	client.Post(fmt.Sprintf("/invitations/%s/accept", inv.Token), url.Values{
		"name": {"New Dev"}, "code": {strings.TrimSpace(code)},
		"password": {"securepass123"},
	}).AssertRedirect("/dashboard")

	client.AssertDatabaseHas("users", db.Values{"email": "newdev@gsuitecorp.dev"})

	// Save & sync Google Workspace connection in preview mode.
	client.ActingAs(&admin).Post("/settings/google-workspace", url.Values{
		"domain":               {"gsuitecorp.dev"},
		"auto_provision_users": {"true"},
		"auto_sync_groups":     {"true"},
		"default_role":         {"member"},
	}).AssertStatus(http.StatusOK)

	client.ActingAs(&admin).Post("/settings/google-workspace/sync", url.Values{
		"demo_mode": {"true"},
	}).AssertStatus(http.StatusOK)

	// Preview must never grant real workspace access.
	client.AssertDatabaseCount("teams", 0)
	client.AssertDatabaseCount("organization_members", 2)
	client.AssertDatabaseCount("users", 2)
}

func TestSessionPaginationAndTrueThreadTimestampOrdering(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(ctx, &user, "Ordering Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	dev := client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.UserID = &user.ID
	})

	store := spanley.NewTraceStore("s3", false)
	oldTime := time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)
	newerTime := time.Date(2026, 12, 10, 15, 30, 0, 0, time.UTC)

	// Ingest a newer session FIRST, then an older session WITH untimestamped metadata lines SECOND.
	_, err = spanley.IngestBatch(ctx, store, services.From(ctx).Pricing, org, &dev, spanley.IngestBatchRequest{
		Sessions: []spanley.IngestSessionInput{
			{
				AgentType:         models.AgentClaudeCode,
				ExternalSessionID: "sess-newer",
				Title:             "Newer Thread",
				SourcePath:        "/tmp/newer.jsonl",
				StartedAt:         &newerTime,
				LastActivityAt:    &newerTime,
				Events: []spanley.IngestEventInput{
					{EventKey: "e1", Sequence: 1, EventType: "user_message", OccurredAt: &newerTime, RawPayload: json.RawMessage(`{"type":"user"}`)},
				},
			},
			{
				AgentType:         models.AgentClaudeCode,
				ExternalSessionID: "sess-older",
				Title:             "Older Thread With Metadata",
				SourcePath:        "/tmp/older.jsonl",
				StartedAt:         &oldTime,
				LastActivityAt:    &oldTime,
				Events: []spanley.IngestEventInput{
					{EventKey: "e1", Sequence: 1, EventType: "user_message", OccurredAt: &oldTime, RawPayload: json.RawMessage(`{"type":"user"}`)},
					// Untimestamped metadata event must NOT bump last_activity_at to now()!
					{EventKey: "e2", Sequence: 2, EventType: "raw", OccurredAt: nil, RawPayload: json.RawMessage(`{"type":"session-owner"}`)},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	older, err := model.Query[models.TraceSession]().WhereEq("external_session_id", "sess-older").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !older.LastActivityAt.Equal(oldTime) {
		t.Fatalf("expected older session last_activity_at=%s, got %s", oldTime, older.LastActivityAt)
	}

	// Create 26 additional sessions so page 2 has rows (perPage = 25).
	batch := make([]spanley.IngestSessionInput, 0, 26)
	for i := range 26 {
		ts := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Hour)
		batch = append(batch, spanley.IngestSessionInput{
			AgentType:         models.AgentCodex,
			ExternalSessionID: fmt.Sprintf("page-sess-%02d", i),
			Title:             fmt.Sprintf("Paged Session %02d", i),
			SourcePath:        fmt.Sprintf("/tmp/page-%02d.jsonl", i),
			StartedAt:         &ts,
			LastActivityAt:    &ts,
			Events: []spanley.IngestEventInput{
				{EventKey: "e1", Sequence: 1, EventType: "user_message", OccurredAt: &ts, RawPayload: json.RawMessage(`{"type":"user"}`)},
			},
		})
	}
	if _, err := spanley.IngestBatch(ctx, store, services.From(ctx).Pricing, org, &dev, spanley.IngestBatchRequest{Sessions: batch}); err != nil {
		t.Fatal(err)
	}

	// Verify /sessions?page=2 binds `page` query parameter properly and returns page 2 with 3 items (28 total -> 25 + 3).
	resp := client.ActingAs(&user).Get("/sessions?page=2").AssertStatus(http.StatusOK)
	resp.AssertInertia("Sessions/Index").
		AssertProp("pagination.page", float64(2)).
		AssertProp("pagination.total", float64(28)).
		AssertProp("pagination.total_pages", float64(2))
}

func TestSessionListMultiValueFiltersSortingAndPageSize(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(ctx, &user, "Filter Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	dev := client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.UserID = &user.ID
	})

	store := spanley.NewTraceStore("s3", false)
	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	session := func(agent, id string, events int, day int) spanley.IngestSessionInput {
		ts := base.AddDate(0, 0, day)
		evs := make([]spanley.IngestEventInput, 0, events)
		for i := range events {
			evs = append(evs, spanley.IngestEventInput{
				EventKey: fmt.Sprintf("e%d", i), Sequence: int64(i + 1), EventType: "user_message",
				OccurredAt: &ts, RawPayload: json.RawMessage(`{"type":"user"}`),
			})
		}
		return spanley.IngestSessionInput{
			AgentType: agent, ExternalSessionID: id, Title: id, SourcePath: "/tmp/" + id,
			StartedAt: &ts, LastActivityAt: &ts, Events: evs,
		}
	}
	_, err = spanley.IngestBatch(ctx, store, services.From(ctx).Pricing, org, &dev, spanley.IngestBatchRequest{Sessions: []spanley.IngestSessionInput{
		session(models.AgentClaudeCode, "claude-small", 1, 0),
		session(models.AgentCodex, "codex-big", 3, 1),
		session(models.AgentAntigravity, "antigravity-mid", 2, 2),
	}})
	if err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&user).
		Get("/sessions?agent=claude_code,codex&sort=events&dir=asc&per_page=50").
		AssertStatus(http.StatusOK).
		AssertInertia("Sessions/Index").
		AssertProp("pagination.total", float64(2)).
		AssertProp("pagination.per_page", float64(50)).
		AssertProp("sessions.0.external_session_id", "claude-small").
		AssertProp("sessions.1.external_session_id", "codex-big")

	client.ActingAs(&user).
		Get("/sessions?from=2026-06-02&to=2026-06-03&sort=title&dir=desc").
		AssertStatus(http.StatusOK).
		AssertInertia("Sessions/Index").
		AssertProp("pagination.total", float64(2)).
		AssertProp("sessions.0.external_session_id", "codex-big")

	client.ActingAs(&user).
		Get("/sessions?search=CODEX").
		AssertStatus(http.StatusOK).
		AssertInertia("Sessions/Index").
		AssertProp("pagination.total", float64(1)).
		AssertProp("sessions.0.external_session_id", "codex-big")

	// Unknown sort keys and page sizes fall back to safe defaults.
	client.ActingAs(&user).
		Get("/sessions?sort=drop_table&per_page=9999").
		AssertStatus(http.StatusOK).
		AssertInertia("Sessions/Index").
		AssertProp("pagination.per_page", float64(25)).
		AssertProp("sessions.0.external_session_id", "antigravity-mid")
}

func TestSessionEventsStreamEveryEventInChunks(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(ctx, &user, "Large Trace Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	dev := client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.UserID = &user.ID
	})

	const total = 1205
	events := make([]spanley.IngestEventInput, 0, total)
	for i := range total {
		events = append(events, spanley.IngestEventInput{
			EventKey:   fmt.Sprintf("off:%d", i),
			Sequence:   int64(i + 1),
			EventType:  "tool_use",
			ToolName:   "Bash",
			RawPayload: json.RawMessage(fmt.Sprintf(`{"type":"assistant","n":%d}`, i)),
		})
	}
	store := spanley.NewTraceStore("s3", false)
	if _, err := spanley.IngestBatch(ctx, store, services.From(ctx).Pricing, org, &dev, spanley.IngestBatchRequest{
		Sessions: []spanley.IngestSessionInput{{
			AgentType:         models.AgentClaudeCode,
			ExternalSessionID: "huge",
			SourcePath:        "/tmp/huge.jsonl",
			Events:            events,
		}},
	}); err != nil {
		t.Fatal(err)
	}

	session, err := model.Query[models.TraceSession]().WhereEq("external_session_id", "huge").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := model.Query[models.TraceEvent]().WhereEq("trace_session_id", session.ID).OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("/sessions/%d/events", session.ID)

	client.ActingAs(&user).GetJSON(url).
		AssertOK().
		AssertJSONCount("events", 1000).
		AssertJSONPath("total", float64(total)).
		AssertJSONPath("events.0.resolved_payload.n", float64(0)).
		AssertJSONPath("next_after", nil).
		AssertJSONPath("page_starts", []any{float64(0), float64(ids[999].ID)})

	client.ActingAs(&user).GetJSON(fmt.Sprintf("%s?after=%d", url, ids[999].ID)).
		AssertOK().
		AssertJSONCount("events", total-1000).
		AssertJSONPath("events.204.resolved_payload.n", float64(total-1)).
		AssertJSONPath("next_after", nil)

	// An explicit upper bound cannot enlarge a page beyond the server limit.
	client.ActingAs(&user).GetJSON(fmt.Sprintf("%s?after=%d&until=%d", url, ids[0].ID, ids[total-1].ID)).
		AssertOK().AssertJSONCount("events", 1000).AssertJSONPath("next_after", float64(ids[1000].ID))

	// Browsers that accept gzip get the page compressed.
	zipped := client.ActingAs(&user).WithHeader("Accept-Encoding", "gzip, deflate, br").GetJSON(url).AssertOK()
	if got := zipped.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	zr, err := gzip.NewReader(strings.NewReader(zipped.Body))
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.NewDecoder(zr).Decode(&page); err != nil || len(page.Events) != 1000 {
		t.Fatalf("gzipped page: %d events, %v", len(page.Events), err)
	}

	outsider := client.Create(factories.User)
	if _, err := spanley.CreateOrganizationForUser(ctx, &outsider, "Other Corp", nil); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&outsider).GetJSON(url).AssertStatus(http.StatusNotFound)
}

func TestSessionEventsClipLongStringsAndServeFullPayloadOnDemand(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(ctx, &user, "Clip Corp", nil)
	if err != nil {
		t.Fatal(err)
	}
	dev := client.Create(factories.Device, func(d *models.Device) {
		d.OrganizationID = org.ID
		d.UserID = &user.ID
	})

	long := strings.Repeat("y", 50_000)
	store := spanley.NewTraceStore("s3", false)
	if _, err := spanley.IngestBatch(ctx, store, services.From(ctx).Pricing, org, &dev, spanley.IngestBatchRequest{
		Sessions: []spanley.IngestSessionInput{{
			AgentType:         models.AgentClaudeCode,
			ExternalSessionID: "clip",
			SourcePath:        "/tmp/clip.jsonl",
			Events: []spanley.IngestEventInput{
				{EventKey: "off:0", Sequence: 1, EventType: "tool_result", RawPayload: json.RawMessage(`{"type":"user","out":"` + long + `"}`)},
				{EventKey: "off:1", Sequence: 2, EventType: "raw", RawPayload: json.RawMessage(`{"type":"attachment","attachment":{"type":"hook_success","stdout":"ok"}}`)},
				{EventKey: "off:2", Sequence: 3, EventType: "user_message", RawPayload: json.RawMessage(`{"type":"user","message":{"content":"hi"}}`)},
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	session, err := model.Query[models.TraceSession]().WhereEq("external_session_id", "clip").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	events, err := model.Query[models.TraceEvent]().WhereEq("trace_session_id", session.ID).OrderBy("sequence").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&user).GetJSON(fmt.Sprintf("/sessions/%d/events", session.ID)).
		AssertOK().
		AssertJSONCount("events", 3).
		AssertJSONPath("events.0.payload_clipped", true).
		AssertJSONPath("events.1.payload_omitted", true).
		AssertJSONPath("events.1.resolved_payload", nil).
		AssertJSONPath("events.2.resolved_payload.message.content", "hi").
		AssertJSONPath("events.2.payload_clipped", false)

	client.ActingAs(&user).GetJSON(fmt.Sprintf("/sessions/%d/events/%d", session.ID, events[0].ID)).
		AssertOK().
		AssertJSONPath("resolved_payload.out", long)
}
