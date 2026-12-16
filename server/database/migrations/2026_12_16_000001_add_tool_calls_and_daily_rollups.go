package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// addToolCallsAndDailyRollups stores each event's tool call count, so session totals can be recounted from their
// events, adds the per-day rollup the dashboard and analytics read instead of scanning every event, and indexes
// events by session and id for the session page, which pages through them in id order.
func addToolCallsAndDailyRollups(ctx context.Context) error {
	if err := schema.Alter(ctx, "trace_events", func(table *schema.Blueprint) {
		table.BigInteger("tool_calls").Default(0)
		table.Index("trace_session_id", "id")
	}); err != nil {
		return err
	}
	// A covering index tried while measuring analytics, before the daily rollup replaced it.
	if _, err := db.Exec(ctx, "drop index if exists trace_events_org_occurred_usage_index"); err != nil {
		return err
	}

	// Count tool calls the way the client did when it sent each event (blocks in a message), so the recount
	// matches the stored session totals.
	if _, err := db.Exec(ctx, `
		update trace_events e set tool_calls = greatest(
			case
				when s.agent_type in ('claude_code', 'claude_cowork') and jsonb_typeof(e.raw_payload->'message'->'content') = 'array'
					then (select count(*) from jsonb_array_elements(e.raw_payload->'message'->'content') b where b->>'type' = 'tool_use')
				when s.agent_type = 'opencode' and jsonb_typeof(e.raw_payload->'content') = 'array'
					then (select count(*) from jsonb_array_elements(e.raw_payload->'content') b where b->>'type' = 'tool')
				else 0
			end,
			case when e.event_type = 'tool_use' or coalesce(e.tool_name, '') <> '' then 1 else 0 end)
		from trace_sessions s
		where s.id = e.trace_session_id
			and (coalesce(e.tool_name, '') <> '' or e.event_type in ('tool_use', 'assistant_message'))
	`); err != nil {
		return err
	}

	if db.From(ctx).Dialect() == db.Postgres {
		// pglz gives up on a value whose first kilobyte doesn't compress, which most trace payloads don't; lz4
		// compresses them about a fifth smaller and reads faster. Existing rows keep their compression.
		if _, err := db.Exec(ctx, "alter table trace_events alter column raw_payload set compression lz4"); err != nil {
			return err
		}
	}

	if err := schema.Create(ctx, "trace_daily_rollups", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("trace_session_id").Constrained().CascadeOnDelete()
		table.Date("day")
		table.String("model").Default("")
		table.String("tool_name").Default("")
		table.String("storage_driver").Default("database")
		table.BigInteger("events").Default(0)
		table.BigInteger("token_events").Default(0)
		table.BigInteger("tool_calls").Default(0)
		table.BigInteger("input_tokens").Default(0)
		table.BigInteger("output_tokens").Default(0)
		table.BigInteger("cache_read_tokens").Default(0)
		table.BigInteger("cache_write_tokens").Default(0)
		table.Decimal("cost_usd", 18, 10).Default(0)
		table.BigInteger("raw_bytes").Default(0)

		table.Unique("trace_session_id", "day", "model", "tool_name", "storage_driver")
		table.Index("organization_id", "day")
	}); err != nil {
		return err
	}

	_, err := db.Exec(ctx, `
		insert into trace_daily_rollups (organization_id, trace_session_id, day, model, tool_name, storage_driver,
			events, token_events, tool_calls, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
			cost_usd, raw_bytes)
		select organization_id, trace_session_id, cast(occurred_at as date), coalesce(model, ''), coalesce(tool_name, ''),
			storage_driver, count(*),
			count(*) filter (where input_tokens + output_tokens + cache_read_tokens + cache_write_tokens > 0),
			sum(tool_calls), sum(input_tokens), sum(output_tokens), sum(cache_read_tokens), sum(cache_write_tokens),
			sum(cost_usd), sum(raw_bytes)
		from trace_events
		group by 1, 2, 3, 4, 5, 6
	`)
	return err
}
