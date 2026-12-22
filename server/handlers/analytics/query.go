package analytics

import (
	"strings"
	"time"

	"app/models"
	"app/spanley"
)

// Query is the whole state of the analytics page, so any view can be bookmarked and shared.
type Query struct {
	Days     int    `json:"days"`
	From     string `json:"from"`
	To       string `json:"to"`
	Team     string `json:"team"`
	User     string `json:"user"`
	Agent    string `json:"agent"`
	Model    string `json:"model"`
	Project  string `json:"project"`
	Branch   string `json:"branch"`
	Device   string `json:"device"`
	Tool     string `json:"tool"`
	Metric   string `json:"metric"`
	Group    string `json:"group"`
	Interval string `json:"interval"`
	By       string `json:"by"`
	Sort     string `json:"sort"`
	Dir      string `json:"dir"`
	Rows     string `json:"rows"`
	Cols     string `json:"cols"`
}

const (
	groupNone   = "total"
	maxDays     = 400
	defaultDays = 30
)

// A dimension splits usage into groups. Its key is SQL over the usage CTE; an empty key means the usage has no
// such attribute.
type dimension struct {
	key string
	// perResponse dimensions vary within a session, so one session can count towards several groups.
	perResponse bool
}

var dimensions = map[string]dimension{
	"team":    {key: "coalesce(u.team_id::text, '')"},
	"user":    {key: "coalesce(u.user_id::text, '')"},
	"agent":   {key: "u.agent_type"},
	"model":   {key: "u.model", perResponse: true},
	"project": {key: "u.project_name"},
	"branch":  {key: "u.git_branch"},
	"device":  {key: "coalesce(u.device_id::text, '')"},
	"tool":    {key: "u.tool_name", perResponse: true},
}

const (
	tokensSQL    = "u.input_tokens + u.output_tokens + u.cache_read_tokens + u.cache_write_tokens"
	cacheRateSQL = "coalesce(sum(u.cache_read_tokens)::float8 / nullif(sum(u.input_tokens + u.cache_read_tokens + u.cache_write_tokens), 0), 0)"
)

// metrics are the measures charts can plot, as SQL aggregates over the usage CTE.
var metrics = map[string]string{
	"cost":       "coalesce(sum(u.cost_usd), 0)::float8",
	"tokens":     "coalesce(sum(" + tokensSQL + "), 0)::float8",
	"sessions":   "count(distinct u.session_id)::float8",
	"tool_calls": "coalesce(sum(u.tool_calls), 0)::float8",
	"events":     "coalesce(sum(u.events), 0)::float8",
	"members":    "count(distinct u.user_id)::float8",
	"cache_rate": cacheRateSQL,
}

// additive reports whether a metric's groups add up to its total, which is what stacking them implies.
func additive(metric, group string) bool {
	switch metric {
	case "cache_rate":
		return false
	case "members":
		return group == groupNone || group == "user"
	case "sessions":
		return !dimensions[group].perResponse
	default:
		return true
	}
}

// rankBy is the aggregate that picks a chart's largest groups. A ratio says nothing about size, so it ranks by volume.
func rankBy(metric string) string {
	if metric == "cache_rate" {
		return metrics["tokens"]
	}
	return metrics[metric]
}

// breakdownSorts whitelists the breakdown's sortable columns; change compares spend with the previous period.
var breakdownSorts = map[string]string{
	"sessions": "sessions", "members": "members", "tool_calls": "tool_calls", "events": "events", "tokens": "tokens",
	"cost": "cost_usd", "cache_rate": "cache_rate", "session_cost": "session_cost", "change": "",
}

// scope is the period and filters every query on the page shares.
type scope struct {
	org  *models.Organization
	from time.Time
	to   time.Time
	// previousFrom starts the equally long period just before, or is zero when retention has already removed
	// part of it and a comparison would mislead.
	previousFrom time.Time
	interval     string
	filter       spanley.SessionFilter
}

// normalize replaces missing and unknown values with defaults and returns the scope they describe.
func (q *Query) normalize(org *models.Organization, now time.Time) scope {
	today := now.UTC().Truncate(24 * time.Hour)
	from, errFrom := time.Parse(time.DateOnly, strings.TrimSpace(q.From))
	to, errTo := time.Parse(time.DateOnly, strings.TrimSpace(q.To))
	if errTo != nil || to.After(today) {
		to = today
	}
	if errFrom == nil && !from.After(to) {
		if oldest := to.AddDate(0, 0, 1-maxDays); from.Before(oldest) {
			from = oldest
		}
		q.Days, q.From, q.To = 0, from.Format(time.DateOnly), to.Format(time.DateOnly)
	} else {
		if q.Days != 7 && q.Days != 30 && q.Days != 90 {
			q.Days = defaultDays
		}
		q.From, q.To = "", ""
		from, to = today.AddDate(0, 0, 1-q.Days), today
	}

	days := int(to.Sub(from).Hours()/24) + 1
	if q.Interval != "day" && q.Interval != "week" && q.Interval != "month" {
		q.Interval = "day"
		if days > 92 {
			q.Interval = "week"
		}
	}
	q.Metric = oneOf(q.Metric, metrics, "cost")
	if q.Group != groupNone {
		q.Group = oneOf(q.Group, dimensions, "agent")
	}
	q.By = oneOf(q.By, dimensions, "team")
	q.Rows = oneOf(q.Rows, dimensions, "user")
	q.Cols = oneOf(q.Cols, dimensions, "model")
	q.Sort = oneOf(q.Sort, breakdownSorts, "cost")
	if q.Dir != "asc" {
		q.Dir = "desc"
	}

	s := scope{org: org, from: from, to: to, interval: q.Interval, filter: spanley.SessionFilter{
		Agent: q.Agent, DeviceID: q.Device, UserID: q.User, TeamID: q.Team, Project: q.Project,
		Branch: q.Branch, Model: q.Model, Tool: q.Tool,
	}}
	previous := from.AddDate(0, 0, -days)
	if org.RetentionDays <= 0 || !previous.Before(today.AddDate(0, 0, -org.RetentionDays)) {
		s.previousFrom = previous
	}
	return s
}

func oneOf[V any](v string, allowed map[string]V, fallback string) string {
	if _, ok := allowed[v]; ok {
		return v
	}
	return fallback
}

func (s scope) compares() bool { return !s.previousFrom.IsZero() }

// withUsage returns a WITH clause defining usage: the filtered rollup rows with their session's attributes.
// Usage lands on the day each response happened, not on the day its session last moved. With the previous
// period included, is_current tells the two apart.
func (s scope) withUsage(includePrevious bool) (string, []any) {
	since := s.from
	if includePrevious && s.compares() {
		since = s.previousFrom
	}
	from, to, sinceDay := s.from.Format(time.DateOnly), s.to.Format(time.DateOnly), since.Format(time.DateOnly)
	sessionWhere, sessionArgs := s.filter.SessionConditions("s")
	usageWhere, usageArgs := s.filter.UsageConditions("r", "s")

	args := append([]any{s.org.ID, sinceDay}, sessionArgs...)
	args = append(args, from, s.org.ID, sinceDay, to)
	args = append(args, usageArgs...)
	return `with matching as (
		select s.*, ` + spanley.SessionTeam("s") + ` as counted_team_id
		from trace_sessions s
		where s.organization_id = ? and s.last_activity_at >= ?::date and ` + sessionWhere + `
	), usage as (
		select r.day, r.day >= ?::date as is_current, r.trace_session_id as session_id,
			r.events, r.tool_calls, r.input_tokens, r.output_tokens, r.cache_read_tokens, r.cache_write_tokens,
			r.cost_usd, r.raw_bytes, r.tool_name, r.storage_driver, ` + spanley.UsageModel("r", "s") + ` as model,
			s.agent_type, coalesce(s.project_name, '') as project_name, coalesce(s.git_branch, '') as git_branch,
			s.device_id, s.user_id, s.counted_team_id as team_id
		from trace_daily_rollups r
		join matching s on s.id = r.trace_session_id
		where r.organization_id = ? and r.day between ?::date and ?::date and ` + usageWhere + `
	)`, args
}
