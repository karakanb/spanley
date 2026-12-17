package dashboard

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/spanley"
)

type DailyActivity struct {
	Day      string  `json:"day"`
	Sessions int64   `json:"sessions"`
	Events   int64   `json:"events"`
	Tokens   int64   `json:"tokens"`
	CostUSD  float64 `json:"cost_usd"`
}

type AgentBreakdown struct {
	AgentType string  `json:"agent_type"`
	Sessions  int64   `json:"sessions"`
	Events    int64   `json:"events"`
	Tokens    int64   `json:"tokens"`
	CostUSD   float64 `json:"cost_usd"`
}

type ProjectSummary struct {
	ProjectName string  `json:"project_name"`
	Sessions    int64   `json:"sessions"`
	Events      int64   `json:"events"`
	Tokens      int64   `json:"tokens"`
	CostUSD     float64 `json:"cost_usd"`
}

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err == spanley.ErrNoOrganization {
		return inertia.Render("Auth/NoOrganization", inertia.Props{})
	}
	if err != nil {
		return web.Fail(err)
	}

	type kpiRow struct {
		TotalSessions int64   `json:"total_sessions"`
		TotalEvents   int64   `json:"total_events"`
		TotalTokens   int64   `json:"total_tokens"`
		InputTokens   int64   `json:"input_tokens"`
		OutputTokens  int64   `json:"output_tokens"`
		CacheTokens   int64   `json:"cache_tokens"`
		ToolCalls     int64   `json:"tool_calls"`
		TotalBytes    int64   `json:"total_bytes"`
		TotalCostUSD  float64 `json:"total_cost_usd"`
	}
	kpi, err := db.SelectOne[kpiRow](r, `
		select
			count(*)::bigint as total_sessions,
			coalesce(sum(event_count), 0)::bigint as total_events,
			coalesce(sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0)::bigint as total_tokens,
			coalesce(sum(input_tokens), 0)::bigint as input_tokens,
			coalesce(sum(output_tokens), 0)::bigint as output_tokens,
			coalesce(sum(cache_read_tokens + cache_write_tokens), 0)::bigint as cache_tokens,
			coalesce(sum(tool_call_count), 0)::bigint as tool_calls,
			coalesce(sum(raw_bytes), 0)::bigint as total_bytes,
			coalesce(sum(estimated_cost_usd), 0)::float8 as total_cost_usd
		from trace_sessions
		where organization_id = ?
	`, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	activeDevices, err := model.Query[models.Device]().
		WhereEq("organization_id", org.ID).
		WhereEq("status", "active").
		Count(r)
	if err != nil {
		return web.Fail(err)
	}
	onlineCutoff := time.Now().UTC().Add(-15 * time.Minute)
	onlineDevices, err := model.Query[models.Device]().
		WhereEq("organization_id", org.ID).
		WhereEq("status", "active").
		WhereGt("last_seen_at", onlineCutoff).
		Count(r)
	if err != nil {
		return web.Fail(err)
	}
	memberCount, err := model.Query[models.OrganizationMember]().
		WhereEq("organization_id", org.ID).
		Count(r)
	if err != nil {
		return web.Fail(err)
	}

	since := time.Now().UTC().AddDate(0, 0, -13)
	// Tokens and spend land on the day each response happened, not on the day its session last moved.
	daily, err := db.Select[DailyActivity](r, `
		with ev as (
			select
				to_char(day, 'YYYY-MM-DD') as day,
				sum(events)::bigint as events,
				sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens)::bigint as tokens,
				sum(cost_usd)::float8 as cost_usd
			from trace_daily_rollups
			where organization_id = ? and day >= cast(? as date)
			group by day
		), ss as (
			select to_char(date_trunc('day', last_activity_at), 'YYYY-MM-DD') as day, count(*)::bigint as sessions
			from trace_sessions
			where organization_id = ? and last_activity_at >= ?
			group by 1
		)
		select
			coalesce(ev.day, ss.day) as day,
			coalesce(ss.sessions, 0) as sessions,
			coalesce(ev.events, 0) as events,
			coalesce(ev.tokens, 0) as tokens,
			coalesce(ev.cost_usd, 0) as cost_usd
		from ev full join ss on ss.day = ev.day
		order by 1 asc
	`, org.ID, since.Format(time.DateOnly), org.ID, since)
	if err != nil {
		return web.Fail(err)
	}

	byAgent, err := db.Select[AgentBreakdown](r, `
		select
			agent_type,
			count(*)::bigint as sessions,
			coalesce(sum(event_count), 0)::bigint as events,
			coalesce(sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0)::bigint as tokens,
			coalesce(sum(estimated_cost_usd), 0)::float8 as cost_usd
		from trace_sessions
		where organization_id = ?
		group by agent_type
		order by sessions desc
	`, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	topProjects, err := db.Select[ProjectSummary](r, `
		select
			coalesce(nullif(project_name, ''), 'unnamed') as project_name,
			count(*)::bigint as sessions,
			coalesce(sum(event_count), 0)::bigint as events,
			coalesce(sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0)::bigint as tokens,
			coalesce(sum(estimated_cost_usd), 0)::float8 as cost_usd
		from trace_sessions
		where organization_id = ?
		group by 1
		order by sessions desc
		limit 6
	`, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	recentSessions, err := model.Query[models.TraceSession]().
		WhereEq("organization_id", org.ID).
		With("user", "device").
		OrderByDesc("last_activity_at").
		OrderByDesc("id").
		Limit(10).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Dashboard", inertia.Props{
		"kpi":            kpi,
		"activeDevices":  activeDevices,
		"onlineDevices":  onlineDevices,
		"memberCount":    memberCount,
		"dailyActivity":  daily,
		"agentBreakdown": byAgent,
		"topProjects":    topProjects,
		"recentSessions": recentSessions,
		"appUrl":         services.From(r).AppURL,
	})
}
