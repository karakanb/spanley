package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"

	"app/models"
	"app/spanley"
)

// DailyQuery asks for usage per day, for API clients that build their own reports.
type DailyQuery struct {
	From    string `json:"from"`
	To      string `json:"to"`
	GroupBy string `json:"group_by"`
	Agent   string `json:"agent"`
	User    string `json:"user_id"`
	Team    string `json:"team_id"`
	Device  string `json:"device_id"`
	Project string `json:"project"`
	Branch  string `json:"branch"`
	Model   string `json:"model"`
	Tool    string `json:"tool"`
}

type InvalidQueryError string

func (e InvalidQueryError) Error() string { return string(e) }

type DailyReport struct {
	From    string           `json:"from"`
	To      string           `json:"to"`
	GroupBy []string         `json:"group_by"`
	Data    []map[string]any `json:"data"`
}

// dailyColumns names each group's column: an ID where names can repeat or change.
var dailyColumns = map[string]string{
	"team": "team_id", "user": "user_id", "agent": "agent", "model": "model", "project": "project", "branch": "branch", "device": "device_id", "tool": "tool",
}

func Daily(ctx context.Context, org *models.Organization, in DailyQuery) (DailyReport, error) {
	for name, v := range map[string]string{"from": in.From, "to": in.To} {
		if v = strings.TrimSpace(v); v != "" {
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				return DailyReport{}, InvalidQueryError(name + " must be a date, such as 2026-01-31.")
			}
		}
	}
	// The page falls back to its default period here; a script would take that for the period it asked for.
	if from, to := strings.TrimSpace(in.From), strings.TrimSpace(in.To); to != "" && (from == "" || from > to) {
		return DailyReport{}, InvalidQueryError("to needs a from date that isn't after it.")
	}
	groups := spanley.SplitFilter(in.GroupBy)
	if len(groups) == 0 {
		groups = []string{"user", "agent", "model"}
	}
	slices.Sort(groups)
	groups = slices.Compact(groups)
	q := Query{From: in.From, To: in.To, Agent: in.Agent, User: in.User, Team: in.Team, Device: in.Device, Project: in.Project, Branch: in.Branch, Model: in.Model, Tool: in.Tool}
	s := q.normalize(org, time.Now())

	keys := []string{"to_char(u.day, 'YYYY-MM-DD')"}
	for _, group := range groups {
		dim, ok := dimensions[group]
		if !ok {
			return DailyReport{}, InvalidQueryError(fmt.Sprintf("group_by can't include %q. Use team, user, agent, model, project, branch, device or tool.", group))
		}
		keys = append(keys, dim.key)
	}
	with, args := s.withUsage(false)
	// The number of key columns varies, so they come back as one array.
	rows, err := db.Select[struct {
		Keys db.JSON[[]string]
		Totals
	}](ctx, with+" select to_jsonb(array["+strings.Join(keys, ", ")+"]::text[]) as keys, "+totalsSQL+" from usage u group by "+strings.Join(keys, ", ")+" order by 1", args...)
	if err != nil {
		return DailyReport{}, fmt.Errorf("daily usage: %w", err)
	}

	out := DailyReport{From: s.from.Format(time.DateOnly), To: s.to.Format(time.DateOnly), GroupBy: groups, Data: make([]map[string]any, len(rows))}
	for i, row := range rows {
		entry := map[string]any{
			"day": row.Keys.V[0], "sessions": row.Sessions, "events": row.Events, "tool_calls": row.ToolCalls,
			"input_tokens": row.InputTokens, "output_tokens": row.OutputTokens, "cache_read_tokens": row.CacheReadTokens,
			"cache_write_tokens": row.CacheWriteTokens, "cost_usd": row.CostUSD,
		}
		for j, group := range groups {
			column, value := dailyColumns[group], row.Keys.V[j+1]
			switch {
			case value == "":
				entry[column] = nil
			case strings.HasSuffix(column, "_id"):
				entry[column] = json.Number(value)
			default:
				entry[column] = value
			}
		}
		out.Data[i] = entry
	}
	return out, nil
}
