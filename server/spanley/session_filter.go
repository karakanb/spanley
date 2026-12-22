package spanley

import (
	"strconv"
	"strings"
)

// FilterNone selects sessions that lack an attribute, such as those without an owner or a team.
const FilterNone = "none"

// SessionFilter narrows sessions the same way on the sessions list and in analytics. Each field holds
// comma-separated values; a session must match one value of every field that is set.
type SessionFilter struct {
	Agent    string
	DeviceID string
	UserID   string
	TeamID   string
	Project  string
	Branch   string
	Model    string
	Tool     string
	Storage  string
}

// SessionTeam is the SQL for the team a session counts towards: the one recorded when it was created or,
// for sessions that predate the team, the first team its owner belongs to now.
func SessionTeam(alias string) string {
	return `coalesce(` + alias + `.team_id, (
		select tm.team_id from team_members tm
		where tm.organization_id = ` + alias + `.organization_id and tm.user_id = ` + alias + `.user_id
		order by tm.id limit 1
	))`
}

// UsageModel is the SQL for the model a rollup row is credited to. Agents that don't name a model on each
// response fall back to the session's.
func UsageModel(rollup, session string) string {
	return "coalesce(nullif(" + rollup + ".model, ''), " + session + ".model_name, '')"
}

// SessionConditions is the SQL that holds for matching sessions, or "true". A model or tool matches a
// session that used it at least once.
func (f SessionFilter) SessionConditions(alias string) (string, []any) {
	var c conditions
	c.values(alias+".agent_type", f.Agent)
	c.values(alias+".project_name", f.Project)
	c.values(alias+".git_branch", f.Branch)
	c.values(alias+".storage_driver", f.Storage)
	c.ids(alias+".device_id", f.DeviceID)
	c.ids(alias+".user_id", f.UserID)
	c.ids(SessionTeam(alias), f.TeamID)
	if used, args := f.UsageConditions("used", alias); used != "true" {
		c.add("exists (select 1 from trace_daily_rollups used where used.trace_session_id = "+alias+".id and "+used+")", args...)
	}
	return c.sql()
}

// UsageConditions is the SQL that holds for the matching part of a session's usage, or "true".
func (f SessionFilter) UsageConditions(rollup, session string) (string, []any) {
	var c conditions
	c.values(UsageModel(rollup, session), f.Model)
	c.values(rollup+".tool_name", f.Tool)
	return c.sql()
}

// SplitFilter splits a comma-separated filter value, dropping blanks and "all".
func SplitFilter(v string) []string {
	var out []string
	for part := range strings.SplitSeq(v, ",") {
		if p := strings.TrimSpace(part); p != "" && p != "all" {
			out = append(out, p)
		}
	}
	return out
}

type conditions struct {
	parts []string
	args  []any
}

func (c *conditions) add(sql string, args ...any) {
	c.parts = append(c.parts, sql)
	c.args = append(c.args, args...)
}

func (c *conditions) values(expr, filter string) {
	var in []any
	none := false
	for _, v := range SplitFilter(filter) {
		if v == FilterNone {
			none = true
		} else {
			in = append(in, v)
		}
	}
	c.anyOf(expr, in, none, "coalesce("+expr+", '') = ''")
}

func (c *conditions) ids(expr, filter string) {
	var in []any
	none := false
	for _, v := range SplitFilter(filter) {
		if v == FilterNone {
			none = true
		} else if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
			in = append(in, id)
		}
	}
	c.anyOf(expr, in, none, expr+" is null")
}

func (c *conditions) anyOf(expr string, in []any, none bool, isNone string) {
	var either []string
	if len(in) > 0 {
		either = append(either, expr+" in ("+placeholders(len(in))+")")
	}
	if none {
		either = append(either, isNone)
	}
	if len(either) > 0 {
		c.add("("+strings.Join(either, " or ")+")", in...)
	}
}

func (c *conditions) sql() (string, []any) {
	if len(c.parts) == 0 {
		return "true", nil
	}
	return strings.Join(c.parts, " and "), c.args
}
