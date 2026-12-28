package feature_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/spanley"
)

type apiPage struct {
	Data      []map[string]any `json:"data"`
	NextAfter *int64           `json:"next_after"`
}

func TestAPITokensReadOneOrganizationAndNothingElse(t *testing.T) {
	client, org, user := memberWithPassword(t)
	ctx := client.Context()
	dev, err := model.Query[models.Device]().WhereEq("organization_id", org.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Hour)
	for _, id := range []string{"a", "b", "c"} {
		ingest(t, client, org, dev, spanley.IngestSessionInput{
			AgentType: models.AgentCodex, ExternalSessionID: id, Title: "Session " + id, ProjectName: "api", ModelName: "gpt-5", LastActivityAt: &at,
			Events: []spanley.IngestEventInput{
				{EventKey: "1", Sequence: 1, EventType: "user_message", ContentPreview: "private words", OccurredAt: &at, RawPayload: json.RawMessage(`{"text":"private words"}`)},
				{EventKey: "2", Sequence: 2, EventType: "assistant_message", Model: "gpt-5", InputTokens: 10, OutputTokens: 5, OccurredAt: &at, RawPayload: json.RawMessage(`{"text":"reply"}`)},
			},
		})
	}
	// A second organization of the same person stays out of the token's reach, even while they look at it.
	other, err := spanley.CreateOrganizationForUser(ctx, &user, "Other", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("users").WhereEq("id", user.ID).Update(ctx, db.Values{"current_organization_id": org.ID}); err != nil {
		t.Fatal(err)
	}
	client.Refresh(&user)

	create := func(form url.Values) string {
		t.Helper()
		page := client.ActingAs(&user).From("/account").Post("/account/tokens", form)
		return page.AssertValid().Flash[string]("api_token")
	}
	usage := create(url.Values{"name": {"BI"}, "expires_days": {"30"}})
	full := create(url.Values{"name": {"Script"}, "transcripts": {"true"}, "expires_days": {"0"}})
	client.ActingAs(&user).Post("/account/tokens", url.Values{"name": {"Bad"}, "expires_days": {"5000"}}).AssertInvalid("expires_days")
	client.ActingAs(&user).Get("/account").AssertPropCount("tokens", 2).AssertDontSee(full)
	client.AssertDatabaseHas("audit_logs", db.Values{"action": "api_token.created", "organization_id": org.ID})
	if _, err := db.Table("users").WhereEq("id", user.ID).Update(ctx, db.Values{"current_organization_id": other.ID}); err != nil {
		t.Fatal(err)
	}

	client.GetJSON("/api/v1/sessions").AssertStatus(401)
	client.WithToken("nonsense").GetJSON("/api/v1/sessions").AssertStatus(401)
	client.WithToken(usage).GetJSON("/api/v1/me").AssertOK().AssertJSON(map[string]any{"organization": map[string]any{"id": org.ID, "name": org.Name}})

	first := client.WithToken(usage).GetJSON("/api/v1/sessions?limit=2").AssertOK().JSON[apiPage]()
	if len(first.Data) != 2 || first.NextAfter == nil || first.Data[0]["title"] != "Session a" || first.Data[0]["input_tokens"] != float64(10) {
		t.Fatalf("first page %+v", first)
	}
	last := client.WithToken(usage).GetJSON(fmt.Sprintf("/api/v1/sessions?limit=2&after=%d", *first.NextAfter)).AssertOK().JSON[apiPage]()
	if len(last.Data) != 1 || last.NextAfter != nil || last.Data[0]["title"] != "Session c" {
		t.Fatalf("last page %+v", last)
	}
	client.WithToken(usage).GetJSON("/api/v1/sessions?updated_since=yesterday").AssertStatus(400)
	if none := client.WithToken(usage).GetJSON("/api/v1/sessions?updated_since=2999-01-01T00:00:00Z").JSON[apiPage](); len(none.Data) != 0 {
		t.Fatalf("updated_since ignored: %+v", none)
	}

	daily := client.WithToken(usage).GetJSON("/api/v1/usage?group_by=agent,model,user").AssertOK().JSON[apiPage]()
	var tokens float64
	for _, row := range daily.Data {
		tokens += row["input_tokens"].(float64)
		if row["agent"] != models.AgentCodex || row["day"] == "" {
			t.Fatalf("usage row %+v", row)
		}
	}
	if tokens != 30 {
		t.Fatalf("usage adds up to %v input tokens: %+v", tokens, daily.Data)
	}
	client.WithToken(usage).GetJSON("/api/v1/usage?group_by=password").AssertStatus(400)
	for _, period := range []string{"from=soon", "to=2026-01-31", "from=2026-02-01&to=2026-01-31"} {
		client.WithToken(usage).GetJSON("/api/v1/usage?" + period).AssertStatus(400)
	}

	// Conversations need their own permission.
	id := fmt.Sprintf("%.0f", first.Data[0]["id"])
	client.WithToken(usage).GetJSON("/api/v1/sessions/" + id).AssertOK().AssertDontSee("private words")
	client.WithToken(usage).GetJSON("/api/v1/sessions/" + id + "/events").AssertStatus(403)
	events := client.WithToken(full).GetJSON("/api/v1/sessions/" + id + "/events?limit=1").AssertOK().JSON[apiPage]()
	if len(events.Data) != 1 || events.NextAfter == nil || events.Data[0]["payload"].(map[string]any)["text"] != "private words" {
		t.Fatalf("events %+v", events)
	}
	client.WithToken(full).GetJSON("/api/v1/sessions/999999").AssertStatus(404)
	client.WithToken(full).GetJSON("/api/v1/sessions/999999/events").AssertStatus(404)

	// A token is not a login and not a device.
	client.WithToken(full).Get("/dashboard").AssertRedirect("/login")
	client.WithToken(full).PostJSON("/api/v1/devices/heartbeat", map[string]any{}).AssertStatus(401)

	// Losing access to the organization ends it, whatever else the owner belongs to.
	if _, err := db.Exec(ctx, "update organization_members set login_disabled = true where organization_id = ? and user_id = ?", org.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	client.WithToken(full).GetJSON("/api/v1/sessions").AssertStatus(403)
	if _, err := db.Exec(ctx, "update organization_members set login_disabled = false where organization_id = ? and user_id = ?", org.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	client.WithToken(full).GetJSON("/api/v1/sessions").AssertOK()

	client.Refresh(&user)
	issued, err := auth.Tokens(ctx, &user)
	if err != nil || len(issued) != 2 {
		t.Fatal(issued, err)
	}
	stranger, _ := spanleyOwner(t, client, org)
	for _, token := range issued {
		client.ActingAs(stranger).Delete(fmt.Sprintf("/account/tokens/%d", token.ID)).AssertStatus(404)
		client.ActingAs(&user).Delete(fmt.Sprintf("/account/tokens/%d", token.ID)).AssertValid()
	}
	client.WithToken(full).GetJSON("/api/v1/sessions").AssertStatus(401)
}
