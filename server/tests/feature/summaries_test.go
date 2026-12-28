package feature_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/ai"
	"go.laravel.com/aitest"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/spanley"
)

func spanleyOwner(t *testing.T, client *laraveltest.Client, org *models.Organization) (*models.User, *models.OrganizationMember) {
	t.Helper()
	member, err := model.Query[models.OrganizationMember]().WhereEq("organization_id", org.ID).WhereEq("role", models.RoleOwner).With("user").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return member.User, &member
}

func conversation(id string, last time.Time, extra ...spanley.IngestEventInput) spanley.IngestSessionInput {
	raw := json.RawMessage(`{}`)
	events := append([]spanley.IngestEventInput{
		{EventKey: "1", Sequence: 1, EventType: "user_message", ContentPreview: "Fix the login bug in " + id, OccurredAt: &last, RawPayload: raw},
		{EventKey: "2", Sequence: 2, EventType: "tool_result", ToolName: "Bash", ContentPreview: "TOOL OUTPUT", OccurredAt: &last, RawPayload: raw},
		{EventKey: "3", Sequence: 3, EventType: "assistant_message", ContentPreview: "Done, the tests pass.", OccurredAt: &last, RawPayload: raw},
	}, extra...)
	return spanley.IngestSessionInput{AgentType: models.AgentClaudeCode, ExternalSessionID: id, LastActivityAt: &last, Events: events}
}

func summaryForm(changes url.Values) url.Values {
	form := url.Values{"enabled": {"true"}, "provider": {"anthropic"}, "api_key": {"sk-test-key"}, "daily_limit": {"200"}, "backfill_days": {"7"}}
	for k, v := range changes {
		form[k] = v
	}
	return form
}

var written = aitest.Structured(spanley.SessionSummary{Title: "Fix the  login bug", Summary: "The agent fixed the login bug\nand the tests pass.", Outcome: models.OutcomeCompleted})

func TestSummariesAreOffUntilAnAdminTurnsThemOn(t *testing.T) {
	client, org, dev := setupIngest(t)
	fake := aitest.New(client).PreventStrayPrompts()
	owner, _ := spanleyOwner(t, client, org)
	quiet := time.Now().UTC().Add(-time.Hour)
	ingest(t, client, org, dev, conversation("one", quiet))
	run := func() {
		t.Helper()
		if err := (jobs.SummarizeSessions{}).Handle(client.Context()); err != nil {
			t.Fatal(err)
		}
	}
	run()
	fake.AssertNothingPrompted()

	member := memberOf(t, client, org)
	client.ActingAs(member).Put("/settings/summaries", summaryForm(nil)).AssertStatus(403)
	client.ActingAs(owner).Put("/settings/summaries", summaryForm(url.Values{"api_key": {""}})).AssertInvalid("api_key")
	client.ActingAs(owner).Put("/settings/summaries", summaryForm(url.Values{"provider": {"ollama"}})).AssertInvalid("provider")
	fake.AssertNothingPrompted()

	// A key the provider rejects is not saved, and its message, which can quote the key, is not shown.
	fake.Respond(aitest.Fail(&ai.ProviderError{Provider: "anthropic", Status: 401, Message: "invalid key sk-test-key"}))
	client.ActingAs(owner).Put("/settings/summaries", summaryForm(nil)).AssertInvalidMessage("provider", "Anthropic rejected the API key")
	client.AssertDatabaseCount("summary_settings", 0)

	fake.Respond(aitest.Text("OK"), written)
	client.ActingAs(owner).Put("/settings/summaries", summaryForm(nil)).AssertValid()
	client.ActingAs(owner).Get("/settings").AssertProp("summaries.has_key", true).AssertProp("summaries.settings.enabled", true).AssertDontSee("sk-test-key")
	stored, err := db.SelectOne[struct{ APIKey string }](client.Context(), "select api_key from summary_settings")
	if err != nil || stored.APIKey == "" || strings.Contains(stored.APIKey, "sk-test-key") {
		t.Fatalf("key stored as %q, %v", stored.APIKey, err)
	}
	run()
	client.AssertDatabaseHas("trace_sessions", db.Values{
		"external_session_id": "one", "summary_title": "Fix the login bug", "summary": "The agent fixed the login bug and the tests pass.", "summary_outcome": "completed",
	})
	sent := fake.Requests()[len(fake.Requests())-1].LastUserText()
	if !strings.Contains(sent, "Fix the login bug in one") || !strings.Contains(sent, "Done, the tests pass.") || strings.Contains(sent, "TOOL OUTPUT") {
		t.Fatalf("sent %q", sent)
	}
	client.ActingAs(owner).Get("/sessions?search=tests+pass").AssertPropCount("sessions", 1)

	// Changing the provider drops the old provider's key instead of sending it to the new one.
	count := len(fake.Requests())
	client.ActingAs(owner).Put("/settings/summaries", summaryForm(url.Values{"provider": {"openai"}, "api_key": {""}})).AssertInvalid("api_key")
	client.ActingAs(owner).Put("/settings/summaries", summaryForm(url.Values{"enabled": {"false"}, "api_key": {""}})).AssertValid()
	client.AssertDatabaseHas("summary_settings", db.Values{"organization_id": org.ID, "enabled": false})
	ingest(t, client, org, dev, conversation("two", quiet))
	run()
	if len(fake.Requests()) != count {
		t.Fatal("a prompt was sent after summaries were turned off")
	}
}

func TestOnlyFinishedSessionsAreSummarizedAndAgainAfterTheyResume(t *testing.T) {
	client, org, dev := setupIngest(t)
	fake := aitest.New(client).PreventStrayPrompts()
	now := time.Now().UTC()
	turnOnSummaries(t, client, org, 200)
	ingest(t, client, org, dev, conversation("quiet", now.Add(-time.Hour)), conversation("busy", now.Add(-5*time.Minute)), conversation("old", now.AddDate(0, 0, -20)))
	silent := conversation("silent", now.Add(-time.Hour))
	silent.Events = silent.Events[1:2]
	ingest(t, client, org, dev, silent)
	run := func(want int) {
		t.Helper()
		if err := (jobs.SummarizeSessions{}).Handle(client.Context()); err != nil {
			t.Fatal(err)
		}
		fake.AssertPromptedCount(want)
	}
	fake.Respond(written, written)
	run(1)
	run(1)
	client.AssertDatabaseHas("trace_sessions", db.Values{"external_session_id": "busy", "summary": nil})
	client.AssertDatabaseHas("trace_sessions", db.Values{"external_session_id": "old", "summary": nil})

	later := now.Add(-40 * time.Minute)
	ingest(t, client, org, dev, conversation("quiet", later, spanley.IngestEventInput{EventKey: "4", Sequence: 4, EventType: "user_message", ContentPreview: "One more thing", OccurredAt: &later, RawPayload: json.RawMessage(`{}`)}))
	run(1) // not within an hour of the last try
	if _, err := db.Exec(client.Context(), "update trace_sessions set summary_attempted_at = summary_attempted_at - interval '2 hours'"); err != nil {
		t.Fatal(err)
	}
	run(2)
}

func TestSummariesRespectTheDailyLimitAndPauseWhenTheProviderFails(t *testing.T) {
	client, org, dev := setupIngest(t)
	fake := aitest.New(client).PreventStrayPrompts()
	quiet := time.Now().UTC().Add(-time.Hour)
	turnOnSummaries(t, client, org, 3)
	for i := range 6 {
		ingest(t, client, org, dev, conversation(fmt.Sprint("s", i), quiet))
	}
	handle := func() {
		t.Helper()
		if err := (jobs.SummarizeSessions{}).Handle(client.Context()); err != nil {
			t.Fatal(err)
		}
	}
	fake.RespondFunc(func(aitest.RecordedRequest) (aitest.Reply, error) { return written, nil })
	handle()
	handle()
	fake.AssertPromptedCount(3)
	owner, _ := spanleyOwner(t, client, org)
	client.ActingAs(owner).Get("/settings").AssertProp("summaries.used_today", 3)

	if _, err := db.Exec(client.Context(), "update summary_settings set daily_limit = 100"); err != nil {
		t.Fatal(err)
	}
	fake.RespondFunc(func(aitest.RecordedRequest) (aitest.Reply, error) {
		return aitest.Reply{}, &ai.InsufficientCreditsError{Provider: "anthropic", Message: "secret detail"}
	})
	handle()
	after := len(fake.Requests())
	handle()
	if len(fake.Requests()) != after {
		t.Fatal("kept calling a failing provider")
	}
	client.ActingAs(owner).Get("/settings").AssertProp("summaries.settings.last_error", "The Anthropic account is out of credit.")

	var session models.TraceSession
	if session, _ = model.Query[models.TraceSession]().WhereNull("summary").First(client.Context()); session.ID == 0 {
		t.Fatal("every session was summarized")
	}
	fake.RespondFunc(func(aitest.RecordedRequest) (aitest.Reply, error) { return written, nil })
	path := fmt.Sprintf("/sessions/%d", session.ID)
	client.ActingAs(owner).From(path).Post(path+"/summary", nil).AssertRedirectBack()
	client.ActingAs(owner).Get(path).AssertProp("session.summary_outcome", "completed").AssertProp("canSummarize", true)
	client.ActingAs(owner).Get("/settings").AssertProp("summaries.settings.last_error", nil)
	member := memberOf(t, client, org)
	client.ActingAs(member).Post(path+"/summary", nil).AssertStatus(403)
	client.ActingAs(member).Get(path).AssertProp("canSummarize", false)
}

func TestLongConversationsKeepTheirStartAndEnd(t *testing.T) {
	client, org, dev := setupIngest(t)
	fake := aitest.New(client).PreventStrayPrompts()
	quiet := time.Now().UTC().Add(-time.Hour)
	turnOnSummaries(t, client, org, 10)
	long := conversation("long", quiet)
	for i := range 400 {
		long.Events = append(long.Events, spanley.IngestEventInput{
			EventKey: fmt.Sprint("m", i), Sequence: int64(10 + i), EventType: "assistant_message", OccurredAt: &quiet,
			ContentPreview: fmt.Sprintf("step %d. %s", i, strings.Repeat("word ", 200)), RawPayload: json.RawMessage(`{}`),
		})
	}
	ingest(t, client, org, dev, long)
	fake.Respond(written)
	if err := services.From(client.Context()).Summaries.Run(client.Context(), time.Minute); err != nil {
		t.Fatal(err)
	}
	if len(fake.Requests()) != 1 {
		t.Fatal("no request")
	}
	sent := fake.Requests()[0].LastUserText()
	if len(sent) > 45<<10 || !strings.Contains(sent, "Fix the login bug in long") || !strings.Contains(sent, "step 399.") || strings.Contains(sent, "step 200.") || !strings.Contains(sent, "left out here") {
		t.Fatalf("sent %d bytes", len(sent))
	}
	if strings.Index(sent, "step 398.") > strings.Index(sent, "step 399.") {
		t.Fatal("the end is out of order")
	}
}

func memberOf(t *testing.T, client *laraveltest.Client, org *models.Organization) *models.User {
	t.Helper()
	user := client.Create(factories.User)
	if _, err := spanley.AddMemberToOrganization(client.Context(), org, &user, models.RoleMember, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	return &user
}

func turnOnSummaries(t *testing.T, client *laraveltest.Client, org *models.Organization, limit int) {
	t.Helper()
	now := time.Now().UTC()
	key := crypt.NewEncrypted("sk-test-key")
	if err := services.From(client.Context()).Summaries.SaveSettings(client.Context(), models.SummarySettings{
		OrganizationID: org.ID, Enabled: true, Provider: models.SummaryAnthropic, APIKey: &key, DailyLimit: limit, BackfillDays: 7, EnabledAt: &now,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestOllamaAddressesReachItsChatAPI(t *testing.T) {
	for address, want := range map[string]string{
		"": "", " http://ollama:11434 ": "http://ollama:11434/v1", "http://ollama:11434/": "http://ollama:11434/v1", "http://ollama:11434/v1/": "http://ollama:11434/v1",
	} {
		if got := spanley.OllamaAPI(address); got != want {
			t.Errorf("%q became %q, want %q", address, got, want)
		}
	}
}
