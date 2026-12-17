package analytics

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
	"app/spanley"
)

type RangeQuery struct {
	Days int `json:"days"`
}

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}

	q, err := r.Query[RangeQuery]()
	if err != nil {
		return web.Fail(err)
	}
	days := q.Days
	if days != 7 && days != 30 && days != 90 {
		days = 30
	}
	today := time.Now().UTC()
	since := today.AddDate(0, 0, 1-days)
	through := today.Format(time.DateOnly)
	// Rollups are per UTC day; a date string keeps the session's time zone out of the comparison.
	sinceDay := since.Format(time.DateOnly)

	type dayPoint struct {
		Day       string  `json:"day"`
		Sessions  int64   `json:"sessions"`
		Events    int64   `json:"events"`
		ToolCalls int64   `json:"tool_calls"`
		InputTok  int64   `json:"input_tokens"`
		OutputTok int64   `json:"output_tokens"`
		CacheTok  int64   `json:"cache_tokens"`
		CostUSD   float64 `json:"cost_usd"`
	}
	// Tokens and spend land on the day each response happened, not on the day its session last moved.
	timeline, err := db.Select[dayPoint](r, `
		select
			to_char(day, 'YYYY-MM-DD') as day,
			count(distinct trace_session_id)::bigint as sessions,
			sum(events)::bigint as events,
			sum(tool_calls)::bigint as tool_calls,
			sum(input_tokens)::bigint as input_tok,
			sum(output_tokens)::bigint as output_tok,
			sum(cache_read_tokens + cache_write_tokens)::bigint as cache_tok,
			sum(cost_usd)::float8 as cost_usd
		from trace_daily_rollups
		where organization_id = ? and day between ?::date and ?::date
		group by day order by day
	`, org.ID, sinceDay, through)
	if err != nil {
		return web.Fail(err)
	}

	type agentStat struct {
		AgentType string  `json:"agent_type"`
		Sessions  int64   `json:"sessions"`
		Events    int64   `json:"events"`
		ToolCalls int64   `json:"tool_calls"`
		Tokens    int64   `json:"tokens"`
		CostUSD   float64 `json:"cost_usd"`
		RawBytes  int64   `json:"raw_bytes"`
	}
	agents, err := db.Select[agentStat](r, `
		select
			agent_type,
			count(distinct s.id)::bigint as sessions,
			coalesce(sum(r.events), 0)::bigint as events,
			coalesce(sum(r.tool_calls), 0)::bigint as tool_calls,
			coalesce(sum(r.input_tokens + r.output_tokens + r.cache_read_tokens + r.cache_write_tokens), 0)::bigint as tokens,
			coalesce(sum(r.cost_usd), 0)::float8 as cost_usd,
			coalesce(sum(r.raw_bytes), 0)::bigint as raw_bytes
		from trace_sessions s
		join trace_daily_rollups r on r.trace_session_id = s.id and r.organization_id = s.organization_id
		where r.organization_id = ? and r.day between ?::date and ?::date
		group by agent_type
		order by sessions desc
	`, org.ID, sinceDay, through)
	if err != nil {
		return web.Fail(err)
	}

	type modelStat struct {
		ModelName string  `json:"model_name"`
		Sessions  int64   `json:"sessions"`
		Tokens    int64   `json:"tokens"`
		CostUSD   float64 `json:"cost_usd"`
	}
	// Per response, since one session often mixes models (a main model plus cheaper sub-agents).
	modelStats, err := db.Select[modelStat](r, `
		select
			coalesce(nullif(r.model, ''), nullif(s.model_name, ''), 'unknown') as model_name,
			count(distinct r.trace_session_id)::bigint as sessions,
			sum(r.input_tokens + r.output_tokens + r.cache_read_tokens + r.cache_write_tokens)::bigint as tokens,
			sum(r.cost_usd)::float8 as cost_usd
		from trace_daily_rollups r
		join trace_sessions s on s.id = r.trace_session_id
		where r.organization_id = ? and r.day between ?::date and ?::date and r.token_events > 0
		group by 1
		order by cost_usd desc, tokens desc
		limit 10
	`, org.ID, sinceDay, through)
	if err != nil {
		return web.Fail(err)
	}

	type contributorStat struct {
		UserID    int64   `json:"user_id"`
		Name      string  `json:"name"`
		Email     string  `json:"email"`
		Sessions  int64   `json:"sessions"`
		Events    int64   `json:"events"`
		ToolCalls int64   `json:"tool_calls"`
		Tokens    int64   `json:"tokens"`
		CostUSD   float64 `json:"cost_usd"`
	}
	contributors, err := db.Select[contributorStat](r, `
		select
			u.id as user_id,
			u.name,
			u.email,
			count(distinct s.id)::bigint as sessions,
			coalesce(sum(r.events), 0)::bigint as events,
			coalesce(sum(r.tool_calls), 0)::bigint as tool_calls,
			coalesce(sum(r.input_tokens + r.output_tokens + r.cache_read_tokens + r.cache_write_tokens), 0)::bigint as tokens,
			coalesce(sum(r.cost_usd), 0)::float8 as cost_usd
		from trace_sessions s
		join trace_daily_rollups r on r.trace_session_id = s.id and r.organization_id = s.organization_id
		join users u on u.id = s.user_id
		where r.organization_id = ? and r.day between ?::date and ?::date
		group by u.id, u.name, u.email
		order by sessions desc
		limit 12
	`, org.ID, sinceDay, through)
	if err != nil {
		return web.Fail(err)
	}

	type toolStat struct {
		ToolName string `json:"tool_name"`
		Calls    int64  `json:"calls"`
	}
	topTools, err := db.Select[toolStat](r, `
		select
			tool_name,
			sum(tool_calls)::bigint as calls
		from trace_daily_rollups
		where organization_id = ? and day between ?::date and ?::date and tool_name <> '' and tool_calls > 0
		group by tool_name
		order by calls desc
		limit 12
	`, org.ID, sinceDay, through)
	if err != nil {
		return web.Fail(err)
	}

	type repoStat struct {
		ProjectName string  `json:"project_name"`
		GitRepo     string  `json:"git_repo"`
		Sessions    int64   `json:"sessions"`
		Events      int64   `json:"events"`
		Tokens      int64   `json:"tokens"`
		CostUSD     float64 `json:"cost_usd"`
	}
	topRepos, err := db.Select[repoStat](r, `
		select
			coalesce(nullif(project_name, ''), 'unnamed') as project_name,
			coalesce(max(git_repo), '') as git_repo,
			count(distinct s.id)::bigint as sessions,
			coalesce(sum(r.events), 0)::bigint as events,
			coalesce(sum(r.input_tokens + r.output_tokens + r.cache_read_tokens + r.cache_write_tokens), 0)::bigint as tokens,
			coalesce(sum(r.cost_usd), 0)::float8 as cost_usd
		from trace_sessions s
		join trace_daily_rollups r on r.trace_session_id = s.id and r.organization_id = s.organization_id
		where r.organization_id = ? and r.day between ?::date and ?::date
		group by 1
		order by sessions desc
		limit 10
	`, org.ID, sinceDay, through)
	if err != nil {
		return web.Fail(err)
	}

	type storageStat struct {
		StorageDriver string `json:"storage_driver"`
		EventCount    int64  `json:"event_count"`
		RawBytes      int64  `json:"raw_bytes"`
	}
	storageStats, err := db.Select[storageStat](r, `
		select
			storage_driver,
			sum(events)::bigint as event_count,
			coalesce(sum(raw_bytes), 0)::bigint as raw_bytes
		from trace_daily_rollups
		where organization_id = ? and day between ?::date and ?::date
		group by storage_driver
	`, org.ID, sinceDay, through)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Analytics/Index", inertia.Props{
		"days":         days,
		"timeline":     timeline,
		"agents":       agents,
		"models":       modelStats,
		"contributors": contributors,
		"topTools":     topTools,
		"topRepos":     topRepos,
		"storageStats": storageStats,
	})
}
