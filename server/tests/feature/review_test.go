package feature_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/database/factories"
	"app/models"
	"app/tests"
	"app/spanley"
)

func exampleSession() spanley.IngestSessionInput {
	return spanley.IngestSessionInput{
		AgentType:         models.AgentOpenCode,
		ExternalSessionID: "test-session",
		SourcePath:        "example",
		Events: []spanley.IngestEventInput{{
			EventKey: "oc:1", EventType: "assistant_message", ContentPreview: "Done",
			RawPayload: json.RawMessage(`{"text":"Done","result":1}`),
		}},
	}
}

func TestReviewSameLengthEdit(t *testing.T) {
	client, org, dev := setupIngest(t)
	s := exampleSession()
	ingest(t, client, org, dev, s)
	s.Events[0].RawPayload = json.RawMessage(`{"text":"Done","result":2}`)
	result := ingest(t, client, org, dev, s)
	ev, err := model.Query[models.TraceEvent]().WhereEq("event_key", "oc:1").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	var stored struct{ Result int }
	if ev.RawPayload == nil || json.Unmarshal(ev.RawPayload.V, &stored) != nil {
		t.Fatal("missing inline event")
	}
	if result.EventsUpdated != 1 || stored.Result != 2 {
		t.Errorf("updates=%d, persisted %s", result.EventsUpdated, ev.RawPayload.V)
	}
}

func TestReviewDeleteOffloadedSession(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(ctx, &user, "Example", nil)
	if err != nil {
		t.Fatal(err)
	}
	dev := client.Create(factories.Device, func(d *models.Device) { d.OrganizationID = org.ID; d.UserID = &user.ID })
	org.TraceStorageDriver = models.StorageDriverS3
	ingest(t, client, org, dev, exampleSession())
	client.AssertDatabaseCount("trace_object_cleanup", 0)
	if n, err := spanley.NewTraceStore("s3", false).DrainUploads(ctx); err != nil || n != 1 {
		t.Fatalf("offloaded %d, err=%v", n, err)
	}
	ev, err := model.Query[models.TraceEvent]().WhereEq("event_key", "oc:1").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ev.StorageKey == nil {
		t.Fatal("expected an offloaded payload")
	}
	if _, err := storage.Use("local").Get(ctx, *ev.StorageKey); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&user).Delete(fmt.Sprintf("/sessions/%d", ev.TraceSessionID))
	client.AssertDatabaseCount("trace_sessions", 0)
	client.AssertDatabaseCount("trace_events", 0)
	if b, err := storage.Use("local").Get(ctx, *ev.StorageKey); err == nil {
		t.Errorf("orphaned payload: %s", b)
	}
}

func TestReviewTeamAttribution(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	user, err := model.Find[models.User](ctx, *dev.UserID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := spanley.CreateOrganizationForUser(ctx, &user, "Second workspace", nil)
	if err != nil {
		t.Fatal(err)
	}
	team := models.Team{OrganizationID: second.ID, Name: "Engineering", Slug: "engineering"}
	if err := model.Create(ctx, &team); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.TeamMember{OrganizationID: second.ID, UserID: user.ID, TeamID: team.ID, Role: "member"}); err != nil {
		t.Fatal(err)
	}
	ingest(t, client, org, dev, exampleSession())
	sess, err := model.Query[models.TraceSession]().WhereEq("organization_id", org.ID).With("team").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sess.TeamID != nil {
		t.Errorf("expected no team for this workspace, got team ID %d from another workspace", *sess.TeamID)
	}
}
