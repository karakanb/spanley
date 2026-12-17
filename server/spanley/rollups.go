package spanley

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"

	"app/models"
)

// Daily rollups (trace_daily_rollups) hold each session's events summed per UTC day, model, tool and storage
// driver, so the dashboard and analytics read a few thousand rows instead of every event.

const rollupColumns = `organization_id, trace_session_id, day, model, tool_name, storage_driver, events, token_events,
	tool_calls, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd, raw_bytes`

// RebuildRollups recounts the rollups of the given sessions from their events; nil recounts every session.
func RebuildRollups(ctx context.Context, sessionIDs []int64) error {
	if sessionIDs != nil && len(sessionIDs) == 0 {
		return nil
	}
	where, args := "", []any(nil)
	if sessionIDs != nil {
		where, args = "where trace_session_id in ("+placeholders(len(sessionIDs))+")", int64Args(sessionIDs)
	}
	if _, err := db.Exec(ctx, "delete from trace_daily_rollups "+where, args...); err != nil {
		return fmt.Errorf("clear daily rollups: %w", err)
	}
	_, err := db.Exec(ctx, `
		insert into trace_daily_rollups (`+rollupColumns+`)
		select organization_id, trace_session_id, cast(occurred_at as date), coalesce(model, ''), coalesce(tool_name, ''),
			storage_driver, count(*),
			count(*) filter (where input_tokens + output_tokens + cache_read_tokens + cache_write_tokens > 0),
			sum(tool_calls), sum(input_tokens), sum(output_tokens), sum(cache_read_tokens), sum(cache_write_tokens),
			sum(cost_usd), sum(raw_bytes)
		from trace_events `+where+`
		group by 1, 2, 3, 4, 5, 6
	`, args...)
	if err != nil {
		return fmt.Errorf("count daily rollups: %w", err)
	}
	return nil
}

type rollupKey struct {
	session             int64
	day                 string
	model, tool, driver string
}

type rollupRow struct {
	org                                                               int64
	events, tokenEvents, tools, in, out, cacheRead, cacheWrite, bytes int64
	cost                                                              float64
}

// addToRollups counts newly stored events into their rollups.
func addToRollups(ctx context.Context, events []models.TraceEvent) error {
	if len(events) == 0 {
		return nil
	}
	sums := map[rollupKey]*rollupRow{}
	var order []rollupKey
	for i := range events {
		ev := &events[i]
		k := rollupKey{ev.TraceSessionID, ev.OccurredAt.UTC().Format(time.DateOnly), deref(ev.Model), deref(ev.ToolName), ev.StorageDriver}
		r, ok := sums[k]
		if !ok {
			r = &rollupRow{org: ev.OrganizationID}
			sums[k] = r
			order = append(order, k)
		}
		r.events++
		if ev.InputTokens+ev.OutputTokens+ev.CacheReadTokens+ev.CacheWriteTokens > 0 {
			r.tokenEvents++
		}
		r.tools += ev.ToolCalls
		r.in += ev.InputTokens
		r.out += ev.OutputTokens
		r.cacheRead += ev.CacheReadTokens
		r.cacheWrite += ev.CacheWriteTokens
		r.bytes += ev.RawBytes
		r.cost += ev.CostUSD.Float64()
	}

	for chunk := range slices.Chunk(order, 2000) {
		if err := upsertRollups(ctx, chunk, sums); err != nil {
			return err
		}
	}
	return nil
}

func upsertRollups(ctx context.Context, keys []rollupKey, sums map[rollupKey]*rollupRow) error {
	values := make([]string, 0, len(keys))
	args := make([]any, 0, len(keys)*15)
	for _, k := range keys {
		r := sums[k]
		values = append(values, "(?, ?, cast(? as date), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, cast(? as numeric), ?)")
		args = append(args, r.org, k.session, k.day, k.model, k.tool, k.driver, r.events, r.tokenEvents, r.tools,
			r.in, r.out, r.cacheRead, r.cacheWrite, usd(r.cost).String(), r.bytes)
	}
	add := func(col string) string { return col + " = trace_daily_rollups." + col + " + excluded." + col }
	_, err := db.Exec(ctx, `
		insert into trace_daily_rollups (`+rollupColumns+`)
		values `+strings.Join(values, ", ")+`
		on conflict (trace_session_id, day, model, tool_name, storage_driver) do update set `+strings.Join([]string{
		add("events"), add("token_events"), add("tool_calls"), add("input_tokens"), add("output_tokens"),
		add("cache_read_tokens"), add("cache_write_tokens"), add("cost_usd"), add("raw_bytes"),
	}, ", "), args...)
	if err != nil {
		return fmt.Errorf("add to daily rollups: %w", err)
	}
	return nil
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

func int64Args(ids []int64) []any {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return args
}
