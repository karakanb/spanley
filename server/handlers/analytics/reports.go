package analytics

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"

	"app/spanley"
)

// otherKey groups everything outside a chart's largest groups.
const otherKey = "__other__"

const (
	chartSeries   = 7
	breakdownRows = 100
	matrixRows    = 12
	matrixCols    = 7
	topSessions   = 10
)

type Totals struct {
	Sessions         int64   `json:"sessions"`
	Members          int64   `json:"members"`
	Events           int64   `json:"events"`
	ToolCalls        int64   `json:"tool_calls"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	Tokens           int64   `json:"tokens"`
	CostUSD          float64 `json:"cost_usd"`
	CacheRate        float64 `json:"cache_rate"`
	SessionCost      float64 `json:"session_cost"`
}

const totalsSQL = `
	count(distinct u.session_id)::bigint as sessions,
	count(distinct u.user_id)::bigint as members,
	coalesce(sum(u.events), 0)::bigint as events,
	coalesce(sum(u.tool_calls), 0)::bigint as tool_calls,
	coalesce(sum(u.input_tokens), 0)::bigint as input_tokens,
	coalesce(sum(u.output_tokens), 0)::bigint as output_tokens,
	coalesce(sum(u.cache_read_tokens), 0)::bigint as cache_read_tokens,
	coalesce(sum(u.cache_write_tokens), 0)::bigint as cache_write_tokens,
	coalesce(sum(` + tokensSQL + `), 0)::bigint as tokens,
	coalesce(sum(u.cost_usd), 0)::float8 as cost_usd,
	` + cacheRateSQL + ` as cache_rate,
	coalesce(sum(u.cost_usd)::float8 / nullif(count(distinct u.session_id), 0), 0) as session_cost`

type Summary struct {
	Current  Totals  `json:"current"`
	Previous *Totals `json:"previous"`
	// Per-session spend, over sessions that spent anything.
	MedianSessionCost float64 `json:"median_session_cost"`
	P90SessionCost    float64 `json:"p90_session_cost"`
	OrgMembers        int64   `json:"org_members"`
	// UnassignedCost is spend no member is credited with.
	UnassignedCost float64 `json:"unassigned_cost_usd"`
}

func (s scope) summary(ctx context.Context) (Summary, error) {
	var out Summary
	with, args := s.withUsage(true)
	rows, err := db.Select[struct {
		IsCurrent bool
		Totals
	}](ctx, with+` select u.is_current, `+totalsSQL+` from usage u group by u.is_current`, args...)
	if err != nil {
		return out, fmt.Errorf("sum usage: %w", err)
	}
	if s.compares() {
		out.Previous = &Totals{}
	}
	for _, row := range rows {
		if row.IsCurrent {
			out.Current = row.Totals
		} else {
			out.Previous = &row.Totals
		}
	}

	with, args = s.withUsage(false)
	spread, err := db.SelectOne[struct {
		Median, P90, Unassigned float64
		OrgMembers              int64
	}](ctx, with+`, spent as (
			select sum(u.cost_usd)::float8 as cost, bool_or(u.user_id is null) as unassigned
			from usage u group by u.session_id having sum(u.cost_usd) > 0
		)
		select
			coalesce(percentile_cont(0.5) within group (order by cost), 0)::float8 as median,
			coalesce(percentile_cont(0.9) within group (order by cost), 0)::float8 as p90,
			coalesce(sum(cost) filter (where unassigned), 0)::float8 as unassigned,
			(select count(*) from organization_members where organization_id = ?)::bigint as org_members
		from spent
	`, append(args, s.org.ID)...)
	if err != nil {
		return out, fmt.Errorf("spread of session spend: %w", err)
	}
	out.MedianSessionCost, out.P90SessionCost = spread.Median, spread.P90
	out.UnassignedCost, out.OrgMembers = spread.Unassigned, spread.OrgMembers
	return out, nil
}

// Label names a group for people.
type Label struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

type TrendPoint struct {
	Day    string             `json:"day"`
	Total  float64            `json:"total"`
	Values map[string]float64 `json:"values"`
}

type Trend struct {
	Series   []Label      `json:"series"`
	Points   []TrendPoint `json:"points"`
	Additive bool         `json:"additive"`
}

// bucketSQL is the first day of the interval a usage row falls in. The interval is always one of three constants.
func (s scope) bucketSQL() string {
	return "to_char(date_trunc('" + s.interval + "', u.day::timestamp), 'YYYY-MM-DD')"
}

// buckets lists every interval in the period, so quiet days show as gaps rather than disappearing.
func (s scope) buckets() []string {
	var out []string
	start := s.from
	switch s.interval {
	case "week":
		start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
	case "month":
		start = start.AddDate(0, 0, 1-start.Day())
	}
	for d := start; !d.After(s.to); {
		out = append(out, d.Format(time.DateOnly))
		switch s.interval {
		case "week":
			d = d.AddDate(0, 0, 7)
		case "month":
			d = d.AddDate(0, 1, 0)
		default:
			d = d.AddDate(0, 0, 1)
		}
	}
	return out
}

func (s scope) trend(ctx context.Context, metric, group string) (Trend, error) {
	out := Trend{Series: []Label{}, Points: []TrendPoint{}, Additive: additive(metric, group)}
	key := "''"
	if group != groupNone {
		key = keyOrNone(group)
	}
	with, args := s.withUsage(false)
	rows, err := db.Select[struct {
		Day     string
		Series  *string
		IsTotal bool
		Value   float64
	}](ctx, with+`, keyed as (
			select u.*, `+key+` as key, `+s.bucketSQL()+` as bucket from usage u
		), top as (
			select u.key from keyed u group by u.key order by `+rankBy(metric)+` desc, u.key limit ?
		), charted as (
			select u.*, case when u.key in (select key from top) then u.key else ? end as series from keyed u
		)
		select u.bucket as day, u.series, grouping(u.series) = 1 as is_total, `+metrics[metric]+` as value
		from charted u
		group by grouping sets ((u.bucket, u.series), (u.bucket))
	`, append(args, chartSeries, otherKey)...)
	if err != nil {
		return out, fmt.Errorf("chart usage: %w", err)
	}

	index := map[string]int{}
	for i, day := range s.buckets() {
		index[day] = i
		out.Points = append(out.Points, TrendPoint{Day: day, Values: map[string]float64{}})
	}
	size := map[string]float64{}
	for _, row := range rows {
		i, ok := index[row.Day]
		if !ok {
			continue
		}
		if row.IsTotal {
			out.Points[i].Total = row.Value
		} else if group != groupNone && row.Series != nil {
			out.Points[i].Values[*row.Series] = row.Value
			size[*row.Series] += row.Value
		}
	}
	if group == groupNone {
		return out, nil
	}
	out.Series, err = s.labels(ctx, group, bySize(size))
	return out, err
}

// bySize orders keys from largest to smallest, with the leftovers last.
func bySize(size map[string]float64) []string {
	keys := make([]string, 0, len(size))
	for k := range size {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		switch {
		case a == otherKey:
			return 1
		case b == otherKey:
			return -1
		case size[a] != size[b]:
			if size[a] > size[b] {
				return -1
			}
			return 1
		default:
			return strings.Compare(a, b)
		}
	})
	return keys
}

func keyOrNone(dim string) string {
	return "coalesce(nullif(" + dimensions[dim].key + ", ''), '" + spanley.FilterNone + "')"
}

type TokenPoint struct {
	Day              string `json:"day"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
}

func (s scope) tokenMix(ctx context.Context) ([]TokenPoint, error) {
	with, args := s.withUsage(false)
	rows, err := db.Select[TokenPoint](ctx, with+`
		select `+s.bucketSQL()+` as day, sum(u.input_tokens)::bigint as input_tokens, sum(u.output_tokens)::bigint as output_tokens,
			sum(u.cache_read_tokens)::bigint as cache_read_tokens, sum(u.cache_write_tokens)::bigint as cache_write_tokens
		from usage u group by 1
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("chart tokens: %w", err)
	}
	found := map[string]TokenPoint{}
	for _, row := range rows {
		found[row.Day] = row
	}
	out := []TokenPoint{}
	for _, day := range s.buckets() {
		point := found[day]
		point.Day = day
		out = append(out, point)
	}
	return out, nil
}

type BreakdownRow struct {
	Label
	Totals
	PreviousCostUSD float64 `json:"previous_cost_usd"`
}

type Breakdown struct {
	Rows []BreakdownRow `json:"rows"`
	// Groups counts every group, including those past the row limit.
	Groups int64 `json:"groups"`
}

// breakdown totals usage per group. A limit of 0 returns every group.
func (s scope) breakdown(ctx context.Context, by, sort, dir string, limit int) (Breakdown, error) {
	out := Breakdown{Rows: []BreakdownRow{}}
	with, args := s.withUsage(true)
	query := with + `, grouped as (
			select key, ` + totalsSQL + ` from (select u.*, ` + keyOrNone(by) + ` as key from usage u where u.is_current) u group by key
		), earlier as (
			select ` + keyOrNone(by) + ` as key, sum(u.cost_usd)::float8 as previous_cost_usd from usage u where not u.is_current group by 1
		)
		select g.*, coalesce(e.previous_cost_usd, 0) as previous_cost_usd, count(*) over ()::bigint as groups
		from grouped g left join earlier e on e.key = g.key
		order by ` + sortSQL(sort) + ` ` + dir + `, g.tokens desc, g.sessions desc, g.key`
	if limit > 0 {
		query += " limit ?"
		args = append(args, limit)
	}
	rows, err := db.Select[struct {
		Key             string
		PreviousCostUSD float64
		Groups          int64
		Totals
	}](ctx, query, args...)
	if err != nil {
		return out, fmt.Errorf("break down usage by %s: %w", by, err)
	}
	keys := make([]string, len(rows))
	for i, row := range rows {
		keys[i] = row.Key
	}
	labels, err := s.labels(ctx, by, keys)
	if err != nil {
		return out, err
	}
	for i, row := range rows {
		out.Groups = row.Groups
		out.Rows = append(out.Rows, BreakdownRow{Label: labels[i], Totals: row.Totals, PreviousCostUSD: row.PreviousCostUSD})
	}
	return out, nil
}

func sortSQL(sort string) string {
	if sort == "change" {
		return "g.cost_usd - coalesce(e.previous_cost_usd, 0)"
	}
	return "g." + breakdownSorts[sort]
}

type MatrixRow struct {
	Label
	Total  float64            `json:"total"`
	Values map[string]float64 `json:"values"`
}

type Matrix struct {
	Columns []Label     `json:"columns"`
	Rows    []MatrixRow `json:"rows"`
	Total   float64     `json:"total"`
}

// matrix crosses two dimensions, keeping the largest groups of each.
func (s scope) matrix(ctx context.Context, metric, rowDim, colDim string) (Matrix, error) {
	out := Matrix{Columns: []Label{}, Rows: []MatrixRow{}}
	with, args := s.withUsage(false)
	rank := rankBy(metric)
	cells, err := db.Select[struct {
		RowKey   string
		ColKey   string
		RowTotal bool
		ColTotal bool
		Value    float64
	}](ctx, with+`, keyed as (
			select u.*, `+keyOrNone(rowDim)+` as rk, `+keyOrNone(colDim)+` as ck from usage u
		), top_rows as (
			select u.rk from keyed u group by u.rk order by `+rank+` desc, u.rk limit ?
		), top_cols as (
			select u.ck from keyed u group by u.ck order by `+rank+` desc, u.ck limit ?
		), crossed as (
			select u.*,
				case when u.rk in (select rk from top_rows) then u.rk else ? end as r,
				case when u.ck in (select ck from top_cols) then u.ck else ? end as c
			from keyed u
		)
		select coalesce(u.r, '') as row_key, coalesce(u.c, '') as col_key,
			grouping(u.c) = 1 as row_total, grouping(u.r) = 1 as col_total, `+metrics[metric]+` as value
		from crossed u
		group by grouping sets ((u.r, u.c), (u.r), (u.c), ())
	`, append(args, matrixRows, matrixCols, otherKey, otherKey)...)
	if err != nil {
		return out, fmt.Errorf("cross %s with %s: %w", rowDim, colDim, err)
	}

	rowSize, colSize, values := map[string]float64{}, map[string]float64{}, map[string]map[string]float64{}
	for _, c := range cells {
		switch {
		case c.RowTotal && c.ColTotal:
			out.Total = c.Value
		case c.RowTotal:
			rowSize[c.RowKey] = c.Value
		case c.ColTotal:
			colSize[c.ColKey] = c.Value
		default:
			if values[c.RowKey] == nil {
				values[c.RowKey] = map[string]float64{}
			}
			values[c.RowKey][c.ColKey] = c.Value
		}
	}
	if out.Columns, err = s.labels(ctx, colDim, bySize(colSize)); err != nil {
		return out, err
	}
	rows, err := s.labels(ctx, rowDim, bySize(rowSize))
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		out.Rows = append(out.Rows, MatrixRow{Label: row, Total: rowSize[row.Key], Values: values[row.Key]})
	}
	return out, nil
}

type HourCount struct {
	// Weekday runs from 1 for Monday to 7, and both fields are UTC.
	Weekday  int   `json:"weekday"`
	Hour     int   `json:"hour"`
	Sessions int64 `json:"sessions"`
}

// starts counts sessions by the hour they began. Rollups are daily, so this reads the sessions themselves.
func (s scope) starts(ctx context.Context) ([]HourCount, error) {
	where, args := s.filter.SessionConditions("s")
	args = append([]any{s.org.ID, s.from.Format(time.DateOnly), s.to.AddDate(0, 0, 1).Format(time.DateOnly)}, args...)
	return db.Select[HourCount](ctx, `
		select extract(isodow from s.started_at)::int as weekday, extract(hour from s.started_at)::int as hour, count(*)::bigint as sessions
		from trace_sessions s
		where s.organization_id = ? and s.started_at >= ?::date and s.started_at < ?::date and `+where+`
		group by 1, 2
	`, args...)
}

type TopSession struct {
	ID             int64     `json:"id"`
	Title          string    `json:"title"`
	AgentType      string    `json:"agent_type"`
	ProjectName    string    `json:"project_name"`
	UserName       string    `json:"user_name"`
	Hostname       string    `json:"hostname"`
	ToolCalls      int64     `json:"tool_calls"`
	Tokens         int64     `json:"tokens"`
	CostUSD        float64   `json:"cost_usd"`
	LastActivityAt time.Time `json:"last_activity_at"`
}

func (s scope) costliest(ctx context.Context) ([]TopSession, error) {
	with, args := s.withUsage(false)
	return db.Select[TopSession](ctx, with+`, ranked as (
			select u.session_id, `+totalsSQL+` from usage u group by u.session_id order by cost_usd desc, tokens desc, u.session_id desc limit ?
		)
		select s.id, coalesce(nullif(s.summary_title, ''), nullif(s.title, ''), s.external_session_id) as title, s.agent_type, coalesce(s.project_name, '') as project_name,
			coalesce(m.name, '') as user_name, coalesce(d.hostname, '') as hostname, r.tool_calls, r.tokens, r.cost_usd, s.last_activity_at
		from ranked r
		join trace_sessions s on s.id = r.session_id
		left join users m on m.id = s.user_id
		left join devices d on d.id = s.device_id
		order by r.cost_usd desc, r.tokens desc, s.id desc
	`, append(args, topSessions)...)
}

type StorageUse struct {
	StorageDriver string `json:"storage_driver"`
	EventCount    int64  `json:"event_count"`
	RawBytes      int64  `json:"raw_bytes"`
}

func (s scope) storage(ctx context.Context) ([]StorageUse, error) {
	with, args := s.withUsage(false)
	return db.Select[StorageUse](ctx, with+`
		select u.storage_driver, sum(u.events)::bigint as event_count, coalesce(sum(u.raw_bytes), 0)::bigint as raw_bytes
		from usage u group by u.storage_driver order by raw_bytes desc
	`, args...)
}

// labels names keys in the order given.
func (s scope) labels(ctx context.Context, dim string, keys []string) ([]Label, error) {
	out := make([]Label, len(keys))
	var lookup []any
	for i, k := range keys {
		out[i] = Label{Key: k, Label: k}
		switch {
		case k == otherKey:
			out[i].Label = "Other"
		case k == spanley.FilterNone:
			out[i].Label = noneLabels[dim]
		default:
			lookup = append(lookup, k)
		}
	}
	query, ok := labelQueries[dim]
	if !ok || len(lookup) == 0 {
		return out, nil
	}
	in := strings.TrimSuffix(strings.Repeat("?, ", len(lookup)), ", ")
	rows, err := db.Select[Label](ctx, strings.Replace(query, ":keys", in, 1), append([]any{s.org.ID}, lookup...)...)
	if err != nil {
		return nil, fmt.Errorf("name %s groups: %w", dim, err)
	}
	found := make(map[string]Label, len(rows))
	for _, row := range rows {
		found[row.Key] = row
	}
	for i := range out {
		if l, ok := found[out[i].Key]; ok {
			out[i] = l
		}
	}
	return out, nil
}

var noneLabels = map[string]string{
	"team": "No team", "user": "Unassigned", "agent": "Unknown agent", "model": "Unknown model",
	"project": "No project", "branch": "No branch", "device": "Deleted device", "tool": "No tool",
}

var labelQueries = map[string]string{
	"team": `select id::text as key, name as label, '' as detail from teams where organization_id = ? and id::text in (:keys)`,
	// Someone who left the organization still owns their sessions, so names come through the sessions.
	"user": `select id::text as key, name as label, email as detail from users
		where id in (select user_id from trace_sessions where organization_id = ?) and id::text in (:keys)`,
	"device": `select id::text as key, name as label, case when hostname = name then os || '/' || arch else hostname end as detail
		from devices where organization_id = ? and id::text in (:keys)`,
	"project": `select project_name as key, project_name as label, coalesce(max(git_repo), '') as detail
		from trace_sessions where organization_id = ? and project_name in (:keys) group by project_name`,
	"branch": `select git_branch as key, git_branch as label,
			case when count(distinct project_name) > 1 then count(distinct project_name) || ' projects' else coalesce(max(project_name), '') end as detail
		from trace_sessions where organization_id = ? and git_branch in (:keys) group by git_branch`,
}

// options lists what each filter can be set to, most recently used first where the list can be long.
func (s scope) options(ctx context.Context) (map[string][]Label, error) {
	const limit = 500
	queries := map[string]string{
		"team": `select id::text as key, name as label, '' as detail from teams where organization_id = ? order by name`,
		"user": `select u.id::text as key, u.name as label, u.email as detail from users u
			join organization_members m on m.user_id = u.id where m.organization_id = ? order by u.name`,
		"device": `select id::text as key, name as label, case when hostname = name then '' else hostname end as detail
			from devices where organization_id = ? order by name`,
		"agent": `select agent_type as key, agent_type as label, '' as detail from trace_sessions where organization_id = ? group by agent_type order by agent_type`,
		"project": `select project_name as key, project_name as label, '' as detail from trace_sessions
			where organization_id = ? and project_name <> '' group by project_name order by max(last_activity_at) desc`,
		"branch": `select git_branch as key, git_branch as label, '' as detail from trace_sessions
			where organization_id = ? and git_branch <> '' group by git_branch order by max(last_activity_at) desc`,
		"model": `select model as key, model as label, '' as detail from (
				select distinct ` + spanley.UsageModel("r", "s") + ` as model
				from trace_daily_rollups r join trace_sessions s on s.id = r.trace_session_id where r.organization_id = ?
			) m where model <> '' order by model`,
		"tool": `select tool_name as key, tool_name as label, '' as detail from trace_daily_rollups
			where organization_id = ? and tool_name <> '' group by tool_name order by sum(tool_calls) desc`,
	}
	out := make(map[string][]Label, len(queries))
	for dim, query := range queries {
		rows, err := db.Select[Label](ctx, query+" limit "+strconv.Itoa(limit), s.org.ID)
		if err != nil {
			return nil, fmt.Errorf("list %s filters: %w", dim, err)
		}
		out[dim] = append(rows, Label{Key: spanley.FilterNone, Label: noneLabels[dim]})
	}
	return out, nil
}
