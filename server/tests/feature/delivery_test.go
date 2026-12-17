package feature_test

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/spanley"
)

func TestExportIncludesAllMatchingSessionsInOrder(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	user, err := model.Find[models.User](ctx, *dev.UserID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `insert into trace_sessions(organization_id,user_id,device_id,agent_type,external_session_id,title,source_path,created_at,updated_at)
 select ?,?,?,'codex',i::text,'='||lpad(i::text,5,'0'),'/repo',now(),now() from generate_series(1,1001) i`, org.ID, user.ID, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	ingest(t, client, org, dev, exampleSession())
	path := "/sessions/export?agent=codex&sort=title&dir=asc&format="
	res := client.ActingAs(&user).Get(path + "json").AssertOK()
	var rows []struct {
		Title string
		User  map[string]any
	}
	if err = json.Unmarshal([]byte(res.Body), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1001 || rows[0].Title != "=00001" || rows[1000].Title != "=01001" {
		t.Fatalf("expected 1001 sorted sessions, got %d", len(rows))
	}
	if _, leaked := rows[0].User["current_organization_id"]; leaked {
		t.Error("export exposed global account state")
	}
	res = client.ActingAs(&user).Get(path + "csv").AssertOK()
	csvRows, err := csv.NewReader(strings.NewReader(res.Body)).ReadAll()
	if err != nil || len(csvRows) != 1002 || csvRows[1][3] != "'=00001" {
		t.Fatalf("expected spreadsheet-safe CSV for all sessions, got %d rows, err=%v", len(csvRows), err)
	}
	client.AssertDatabaseHas("audit_logs", db.Values{"organization_id": org.ID, "action": "sessions.exported"})
}

func TestLostHeartbeatRedeliversCommandOnceLeaseExpires(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	token := "test-device"
	if _, err := db.Table("devices").WhereEq("id", dev.ID).Update(ctx, db.Values{"token_hash": spanley.HashToken(token)}); err != nil {
		t.Fatal(err)
	}
	cmd := models.DeviceCommand{OrganizationID: org.ID, DeviceID: dev.ID, CommandType: "diagnostics", Status: "pending", Payload: db.NewJSON(map[string]any{})}
	if err := model.Create(ctx, &cmd); err != nil {
		t.Fatal(err)
	}
	api := client.WithToken(token)
	hb := func(n int) {
		api.PostJSON("/api/v1/devices/heartbeat", map[string]string{}).AssertOK().AssertJSONCount("pending_commands", n)
	}
	hb(1)
	hb(0)
	if _, err := db.Table("device_commands").WhereEq("id", cmd.ID).Update(ctx, db.Values{"dispatched_at": time.Now().UTC().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	hb(1)
	path := fmt.Sprintf("/api/v1/devices/commands/%d/result", cmd.ID)
	for _, out := range []string{"original", "retry"} {
		api.PostJSON(path, map[string]any{"status": "completed", "output": out}).AssertOK()
	}
	hb(0)
	client.AssertDatabaseHas("device_commands", db.Values{"id": cmd.ID, "output": "original"})
	count, err := model.Query[models.AuditLog]().WhereEq("action", "device.command_completed").Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("expected one completion audit, got %d: %v", count, err)
	}
}

func TestMissingTraceObjectIsNotReportedAsACompletePage(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	user, err := model.Find[models.User](ctx, *dev.UserID)
	if err != nil {
		t.Fatal(err)
	}
	ingest(t, client, org, dev, exampleSession())
	ev, err := model.Query[models.TraceEvent]().First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Table("trace_events").WhereEq("id", ev.ID).Update(ctx, db.Values{"storage_key": "traces/unavailable.json", "raw_payload": nil, "storage_driver": "s3"}); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&user).GetJSON(fmt.Sprintf("/sessions/%d/events", ev.TraceSessionID)).AssertStatus(503)
	client.ActingAs(&user).GetJSON(fmt.Sprintf("/sessions/%d/events/%d", ev.TraceSessionID, ev.ID)).AssertStatus(503)
}

func TestSessionPagesRespectByteBudget(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	user, err := model.Find[models.User](ctx, *dev.UserID)
	if err != nil {
		t.Fatal(err)
	}
	s := exampleSession()
	for _, key := range []string{"oc:2", "oc:3"} {
		e := s.Events[0]
		e.EventKey = key
		s.Events = append(s.Events, e)
	}
	ingest(t, client, org, dev, s)
	if _, err := db.Table("trace_events").WhereEq("organization_id", org.ID).Update(ctx, db.Values{"raw_bytes": 5 << 20}); err != nil {
		t.Fatal(err)
	}
	rows, err := model.Query[models.TraceEvent]().WhereEq("organization_id", org.ID).OrderBy("id").Get(ctx)
	if err != nil || len(rows) != 3 {
		t.Fatalf("events: %d, %v", len(rows), err)
	}
	path := fmt.Sprintf("/sessions/%d/events", rows[0].TraceSessionID)
	web := client.ActingAs(&user)
	web.GetJSON(path).AssertOK().AssertJSONCount("events", 1).AssertJSONPath("page_starts", []any{float64(0), float64(rows[0].ID), float64(rows[1].ID)})
	web.GetJSON(fmt.Sprintf("%s?after=%d&until=%d", path, rows[0].ID, rows[2].ID)).AssertOK().AssertJSONCount("events", 1).AssertJSONPath("next_after", float64(rows[1].ID))
	web.GetJSON(fmt.Sprintf("%s?after=%d", path, rows[2].ID)).AssertOK().AssertJSONCount("events", 0).AssertJSONPath("next_after", nil)
}

func TestIngestHonorsAgentPolicyBeforeWritingBatch(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	token := "device-policy"
	if _, err := db.Table("devices").WhereEq("id", dev.ID).Update(ctx, db.Values{"token_hash": spanley.HashToken(token), "watched_agents": db.NewJSON([]string{models.AgentCodex, models.AgentOpenCode})}); err != nil {
		t.Fatal(err)
	}
	org.Settings.V.AllowedAgents = []string{models.AgentOpenCode, models.AgentClaudeCode}
	if _, err := db.Table("organizations").WhereEq("id", org.ID).Update(ctx, db.Values{"settings": org.Settings}); err != nil {
		t.Fatal(err)
	}
	api := client.WithToken(token)
	for _, agent := range []string{models.AgentClaudeCode, models.AgentCodex} {
		blocked := exampleSession()
		blocked.AgentType = agent
		api.PostJSON("/api/v1/ingest/batch", spanley.IngestBatchRequest{Sessions: []spanley.IngestSessionInput{exampleSession(), blocked}}).AssertStatus(403)
	}
	if n, err := model.Query[models.TraceSession]().WhereEq("organization_id", org.ID).Count(ctx); err != nil || n != 0 {
		t.Fatalf("partial batch: %d, %v", n, err)
	}
	api.PostJSON("/api/v1/devices/heartbeat", map[string]string{}).AssertOK().AssertJSONPath("watched_agents", []any{models.AgentOpenCode})
	api.PostJSON("/api/v1/ingest/batch", spanley.IngestBatchRequest{Sessions: []spanley.IngestSessionInput{exampleSession()}}).AssertOK()
}

func TestDevicePatchPreservesPolicyAndCannotRestoreRevokedToken(t *testing.T) {
	client, _, dev := setupIngest(t)
	ctx := client.Context()
	user, err := model.Find[models.User](ctx, *dev.UserID)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/devices/%d", dev.ID)
	admin := client.ActingAs(&user)
	admin.PatchJSON(path, map[string]any{"name": "new name"})
	current, err := model.Find[models.Device](ctx, dev.ID)
	if err != nil || current.Name != "new name" || !current.RemoteConfig.V.RedactSecrets || !current.RemoteConfig.V.AllowRemoteCommands {
		t.Errorf("partial update lost policy: %+v, %v", current.RemoteConfig.V, err)
	}
	admin.PatchJSON(path, map[string]any{"watched_agents": []string{}, "allow_remote_commands": false})
	current, err = model.Find[models.Device](ctx, dev.ID)
	if err != nil || len(current.WatchedAgents.V) != 0 || current.RemoteConfig.V.AllowRemoteCommands {
		t.Fatal("explicit empty list or false setting ignored")
	}
	admin.DeleteJSON(path, nil)
	client.AssertDatabaseHas("devices", db.Values{"id": dev.ID, "status": "revoked"})
	admin.PatchJSON(path, map[string]any{"status": "active"}).AssertStatus(409)
	client.AssertDatabaseHas("devices", db.Values{"id": dev.ID, "status": "revoked"})
}
