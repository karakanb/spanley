package feature_test

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/spanley"
)

type analyticsGroup struct {
	Key             string  `json:"key"`
	Label           string  `json:"label"`
	Sessions        int64   `json:"sessions"`
	Members         int64   `json:"members"`
	ToolCalls       int64   `json:"tool_calls"`
	Tokens          int64   `json:"tokens"`
	CostUSD         float64 `json:"cost_usd"`
	PreviousCostUSD float64 `json:"previous_cost_usd"`
}

type analyticsPage struct {
	Summary struct {
		Current        analyticsGroup  `json:"current"`
		Previous       *analyticsGroup `json:"previous"`
		UnassignedCost float64         `json:"unassigned_cost_usd"`
		OrgMembers     int64           `json:"org_members"`
	} `json:"summary"`
	Trend struct {
		Series   []analyticsGroup `json:"series"`
		Additive bool             `json:"additive"`
		Points   []struct {
			Day    string             `json:"day"`
			Total  float64            `json:"total"`
			Values map[string]float64 `json:"values"`
		} `json:"points"`
	} `json:"trend"`
	Breakdown struct {
		Rows   []analyticsGroup `json:"rows"`
		Groups int64            `json:"groups"`
	} `json:"breakdown"`
	Matrix struct {
		Total float64 `json:"total"`
		Rows  []struct {
			Key    string             `json:"key"`
			Total  float64            `json:"total"`
			Values map[string]float64 `json:"values"`
		} `json:"rows"`
	} `json:"matrix"`
	Starts []struct {
		Sessions int64 `json:"sessions"`
	} `json:"starts"`
	TopSessions []struct {
		ID int64 `json:"id"`
	} `json:"topSessions"`
}

// analyticsFixture is an organization with Ada in Platform, Grace in no team, and a device nobody owns.
type analyticsFixture struct {
	client   *laraveltest.Client
	org      *models.Organization
	ada      models.User
	grace    models.User
	platform models.Team
}

func (f analyticsFixture) page(t *testing.T, query string) analyticsPage {
	t.Helper()
	var props analyticsPage
	top := f.client.ActingAs(&f.ada).Get("/analytics?" + query).AssertOK()
	top.AssertInertiaMatches(func(p *webtest.JSON) {
		p.Where("summary", into(&props.Summary)).Where("trend", into(&props.Trend)).Where("breakdown", into(&props.Breakdown)).Etc()
	})
	top.AssertInertia("Analytics/Index").LoadDeferredProps().AssertInertiaMatches(func(p *webtest.JSON) {
		p.Where("matrix", into(&props.Matrix)).Where("starts", into(&props.Starts)).Where("topSessions", into(&props.TopSessions)).Etc()
	})
	return props
}

// into copies a page prop out of an assertion.
func into[T any](dst *T) func(T) bool {
	return func(v T) bool { *dst = v; return true }
}

func setupAnalytics(t *testing.T) analyticsFixture {
	t.Helper()
	client, org, adaDevice := setupIngest(t)
	ctx := client.Context()
	ada, err := model.Find[models.User](ctx, *adaDevice.UserID)
	if err != nil {
		t.Fatal(err)
	}
	grace := client.Create(factories.User)
	if _, err := spanley.AddMemberToOrganization(ctx, org, &grace, models.RoleMember, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	graceDevice := client.Create(factories.Device, func(d *models.Device) { d.OrganizationID, d.UserID = org.ID, &grace.ID })
	unowned := client.Create(factories.Device, func(d *models.Device) { d.OrganizationID, d.UserID = org.ID, nil })

	now := time.Now().UTC()
	lastWeek := now.AddDate(0, 0, -8)
	use := func(key, name, tool string, at time.Time, tokens int64) spanley.IngestEventInput {
		return spanley.IngestEventInput{EventKey: key, EventType: "assistant_message", Model: name, ToolName: tool, OutputTokens: tokens, OccurredAt: &at, RawPayload: json.RawMessage(`{}`)}
	}
	session := func(id, agent, project string, events ...spanley.IngestEventInput) spanley.IngestSessionInput {
		return spanley.IngestSessionInput{AgentType: agent, ExternalSessionID: id, SourcePath: "/tmp/" + id, ProjectName: project, GitBranch: "main", ModelName: "claude-opus-5-5", Events: events}
	}
	// Ada mixes two models in one session, and worked before the current week too.
	ingest(t, client, org, adaDevice,
		session("ada-now", models.AgentClaudeCode, "api", use("1", "claude-opus-5-5", "Bash", now, 1000), use("2", "claude-haiku-5-5", "", now, 200)),
		session("ada-before", models.AgentClaudeCode, "api", use("1", "claude-opus-5-5", "", lastWeek, 500)))
	ingest(t, client, org, graceDevice, session("grace-now", models.AgentCodex, "", use("1", "", "shell", now, 30)))
	ingest(t, client, org, unowned, session("nobody-now", models.AgentCodex, "web", use("1", "claude-opus-5-5", "", now, 4)))

	// The team is created after the sessions, as it is for an organization that starts using teams later.
	client.ActingAs(&ada).Post("/team/groups", url.Values{"name": {"Platform"}}).AssertOK()
	platform, err := model.Query[models.Team]().WhereEq("organization_id", org.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&ada).Post(fmt.Sprintf("/team/groups/%d/members", platform.ID), url.Values{"user_id": {fmt.Sprint(ada.ID)}}).AssertOK()

	// Another organization's usage must never appear.
	stranger := client.Create(factories.User)
	other, err := spanley.CreateOrganizationForUser(ctx, &stranger, "Elsewhere", nil)
	if err != nil {
		t.Fatal(err)
	}
	otherDevice := client.Create(factories.Device, func(d *models.Device) { d.OrganizationID, d.UserID = other.ID, &stranger.ID })
	ingest(t, client, other, otherDevice, session("stranger", models.AgentClaudeCode, "api", use("1", "claude-opus-5-5", "Bash", now, 9_000_000)))

	return analyticsFixture{client: client, org: org, ada: ada, grace: grace, platform: platform}
}

func groupsByKey(rows []analyticsGroup) map[string]analyticsGroup {
	out := map[string]analyticsGroup{}
	for _, r := range rows {
		out[r.Key] = r
	}
	return out
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestAnalyticsBreaksUsageDownByEveryDimension(t *testing.T) {
	f := setupAnalytics(t)

	p := f.page(t, "days=7&by=team")
	if c := p.Summary.Current; c.Tokens != 1234 || c.Sessions != 3 || c.Members != 2 || c.ToolCalls != 2 {
		t.Fatalf("summary: %+v", c)
	}
	if p.Summary.Previous == nil || p.Summary.Previous.Tokens != 500 || p.Summary.OrgMembers != 2 || p.Summary.UnassignedCost <= 0 {
		t.Fatalf("summary: %+v", p.Summary)
	}
	platform := fmt.Sprint(f.platform.ID)
	teams := groupsByKey(p.Breakdown.Rows)
	if len(teams) != 2 || teams[platform].Label != "Platform" || teams[platform].Tokens != 1200 || teams["none"].Tokens != 34 || teams["none"].Label != "No team" {
		t.Fatalf("teams: %+v", p.Breakdown.Rows)
	}
	if !near(teams[platform].PreviousCostUSD, p.Summary.Previous.CostUSD) || teams[platform].PreviousCostUSD <= 0 {
		t.Fatalf("previous spend: %+v", teams[platform])
	}

	for by, want := range map[string]map[string]int64{
		"user":    {fmt.Sprint(f.ada.ID): 1200, fmt.Sprint(f.grace.ID): 30, "none": 4},
		"agent":   {models.AgentClaudeCode: 1200, models.AgentCodex: 34},
		"model":   {"claude-opus-5-5": 1034, "claude-haiku-5-5": 200},
		"project": {"api": 1200, "none": 30, "web": 4},
		"branch":  {"main": 1234},
		"tool":    {"Bash": 1000, "shell": 30, "none": 204},
	} {
		got := f.page(t, "days=7&by="+by).Breakdown
		rows := groupsByKey(got.Rows)
		if len(rows) != len(want) || got.Groups != int64(len(want)) {
			t.Fatalf("%s: %+v", by, got.Rows)
		}
		for key, tokens := range want {
			if rows[key].Tokens != tokens {
				t.Fatalf("%s %s: got %+v, want %d tokens", by, key, rows[key], tokens)
			}
		}
	}
	if got := f.page(t, "days=7&by=device").Breakdown.Groups; got != 3 {
		t.Fatalf("devices: %d", got)
	}
	if rows := f.page(t, "days=7&by=user&sort=tokens&dir=asc").Breakdown.Rows; rows[0].Key != "none" || rows[2].Tokens != 1200 {
		t.Fatalf("sorted: %+v", rows)
	}
}

func TestAnalyticsFiltersMatchTheSessionsList(t *testing.T) {
	f := setupAnalytics(t)
	today := time.Now().UTC().Format(time.DateOnly)

	for _, c := range []struct {
		analytics, sessions string
		tokens              int64
		count               int
	}{
		{fmt.Sprintf("team=%d", f.platform.ID), fmt.Sprintf("team_id=%d", f.platform.ID), 1200, 1},
		{"team=none", "team_id=none", 34, 2},
		{"user=none", "user_id=none", 4, 1},
		{fmt.Sprintf("user=%d,none", f.grace.ID), fmt.Sprintf("user_id=%d,none", f.grace.ID), 34, 2},
		{"project=none", "project=none", 30, 1},
		{"branch=main&agent=codex", "branch=main&agent=codex", 34, 2},
		// A secondary model still finds its session, but only that model's share is counted.
		{"model=claude-haiku-5-5", "model=claude-haiku-5-5", 200, 1},
		{"tool=Bash", "tool=Bash", 1000, 1},
		{"tool=Bash&agent=codex", "tool=Bash&agent=codex", 0, 0},
	} {
		p := f.page(t, "days=7&"+c.analytics)
		if p.Summary.Current.Tokens != c.tokens || p.Summary.Current.Sessions != int64(c.count) || len(p.TopSessions) != c.count {
			t.Fatalf("%s: %+v, %d top sessions", c.analytics, p.Summary.Current, len(p.TopSessions))
		}
		var starts int64
		for _, s := range p.Starts {
			starts += s.Sessions
		}
		if starts != int64(c.count) {
			t.Fatalf("%s: %d sessions started, want %d", c.analytics, starts, c.count)
		}
		f.client.ActingAs(&f.ada).Get("/sessions?from=" + today + "&" + c.sessions).AssertOK().AssertInertiaMatches(func(p *webtest.JSON) { p.Count("sessions", c.count).Etc() })
	}
}

func TestAnalyticsChartsAddUp(t *testing.T) {
	f := setupAnalytics(t)

	p := f.page(t, "days=7&metric=tokens&group=team&rows=user&cols=model")
	if len(p.Trend.Points) != 7 || !p.Trend.Additive || len(p.Trend.Series) != 2 || p.Trend.Series[0].Label != "Platform" {
		t.Fatalf("trend: %+v", p.Trend)
	}
	last := p.Trend.Points[6]
	if last.Total != 1234 || last.Values[fmt.Sprint(f.platform.ID)] != 1200 || last.Values["none"] != 34 || p.Trend.Points[0].Total != 0 {
		t.Fatalf("points: %+v", p.Trend.Points)
	}
	if p.Matrix.Total != 1234 || p.Matrix.Rows[0].Total != 1200 || p.Matrix.Rows[0].Values["claude-haiku-5-5"] != 200 {
		t.Fatalf("matrix: %+v", p.Matrix)
	}

	// One session used two models, so per-model session counts exceed the total and must not be stacked.
	p = f.page(t, "days=7&metric=sessions&group=model")
	if last := p.Trend.Points[6]; p.Trend.Additive || last.Total != 3 || last.Values["claude-opus-5-5"] != 3 || last.Values["claude-haiku-5-5"] != 1 {
		t.Fatalf("sessions by model: %+v", p.Trend)
	}

	// Groups past the limit are folded into Other without losing anything.
	now := time.Now().UTC()
	dev, err := model.Query[models.Device]().WhereEq("organization_id", f.org.ID).WhereEq("user_id", f.ada.ID).First(f.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i := range 9 {
		ingest(t, f.client, f.org, dev, spanley.IngestSessionInput{AgentType: models.AgentCodex, ExternalSessionID: fmt.Sprint("p", i), SourcePath: "/tmp/p", ProjectName: fmt.Sprint("project-", i),
			Events: []spanley.IngestEventInput{{EventKey: "1", OutputTokens: int64(100 + i), OccurredAt: &now, RawPayload: json.RawMessage(`{}`)}}})
	}
	p = f.page(t, "days=7&metric=tokens&group=project&interval=month&rows=project&cols=agent")
	var sum float64
	for _, point := range p.Trend.Points {
		for _, v := range point.Values {
			sum += v
		}
	}
	if n := len(p.Trend.Series); n != 8 || p.Trend.Series[7].Label != "Other" || sum != 1234+936 {
		t.Fatalf("other: %d series, sum %v", n, sum)
	}
}

func TestAnalyticsComparesOnlyPeriodsItStillHas(t *testing.T) {
	f := setupAnalytics(t)
	if _, err := db.Table("organizations").WhereEq("id", f.org.ID).Update(f.client.Context(), db.Values{"retention_days": 30}); err != nil {
		t.Fatal(err)
	}
	if f.page(t, "days=7").Summary.Previous == nil {
		t.Fatal("expected a comparison within retention")
	}
	if p := f.page(t, "days=30").Summary.Previous; p != nil {
		t.Fatalf("compared with a period retention removed: %+v", p)
	}
	day := time.Now().UTC().AddDate(0, 0, -8).Format(time.DateOnly)
	if c := f.page(t, "from="+day+"&to="+day).Summary.Current; c.Tokens != 500 || c.Sessions != 1 {
		t.Fatalf("custom range: %+v", c)
	}
	// Unknown values fall back rather than reaching SQL.
	f.client.ActingAs(&f.ada).Get("/analytics?metric=x&group=';--&by=x&sort=x&dir=x&rows=x&cols=x&interval=x&from=x&user=x").AssertOK()
}

func TestAnalyticsExportHoldsEveryGroup(t *testing.T) {
	f := setupAnalytics(t)
	res := f.client.ActingAs(&f.ada).Get("/analytics/export?days=7&by=user&sort=tokens")
	res.AssertOK()
	rows, err := csv.NewReader(strings.NewReader(res.Body)).ReadAll()
	if err != nil || len(rows) != 4 || rows[1][0] != f.ada.Name || rows[1][1] != f.ada.Email || rows[3][0] != "Unassigned" {
		t.Fatalf("export: %v %v", rows, err)
	}
	f.client.AssertDatabaseHas("audit_logs", db.Values{"action": "analytics.exported", "organization_id": f.org.ID})
}

func TestOnlyAdminsChangeTeamMembership(t *testing.T) {
	f := setupAnalytics(t)
	path := fmt.Sprintf("/team/groups/%d/members", f.platform.ID)
	f.client.ActingAs(&f.grace).Post(path, url.Values{"user_id": {fmt.Sprint(f.grace.ID)}}).AssertStatus(403)
	f.client.ActingAs(&f.grace).Delete(fmt.Sprintf("%s/%d", path, f.ada.ID)).AssertStatus(403)
	f.client.ActingAs(&f.ada).Delete(fmt.Sprintf("%s/%d", path, f.ada.ID)).AssertOK()
	f.client.AssertDatabaseCount("team_members", 0)
	f.client.ActingAs(&f.ada).Delete(fmt.Sprintf("%s/%d", path, f.ada.ID)).AssertStatus(404)
}
