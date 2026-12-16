package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTracesAndAuditTables(ctx context.Context) error {
	if err := schema.Create(ctx, "trace_sessions", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("device_id").Nullable().Constrained().NullOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.ForeignID("team_id").Nullable().Constrained().NullOnDelete()
		table.String("agent_type")
		table.String("external_session_id")
		table.String("title").Nullable()
		table.Text("source_path")
		table.Text("working_directory").Nullable()
		table.String("project_name").Nullable()
		table.String("git_repo").Nullable()
		table.String("git_branch").Nullable()
		table.String("model_name").Nullable()
		table.String("agent_version").Nullable()
		table.String("status").Default("active")
		table.BigInteger("event_count").Default(0)
		table.BigInteger("turn_count").Default(0)
		table.BigInteger("tool_call_count").Default(0)
		table.BigInteger("input_tokens").Default(0)
		table.BigInteger("output_tokens").Default(0)
		table.BigInteger("cache_read_tokens").Default(0)
		table.BigInteger("cache_write_tokens").Default(0)
		table.Decimal("estimated_cost_usd", 12, 6).Default(0)
		table.BigInteger("raw_bytes").Default(0)
		table.String("storage_driver").Default("database")
		table.String("storage_key").Nullable()
		table.JSONB("metadata").Default("{}")
		table.Timestamp("started_at").UseCurrent()
		table.Timestamp("last_activity_at").UseCurrent()
		table.Timestamps()

		table.Unique("organization_id", "agent_type", "external_session_id")
		table.Index("organization_id", "last_activity_at")
		table.Index("organization_id", "agent_type")
		table.Index("organization_id", "user_id")
		table.Index("organization_id", "device_id")
		table.Index("organization_id", "project_name")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "trace_events", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("trace_session_id").Constrained().CascadeOnDelete()
		table.BigInteger("sequence").Default(0)
		table.String("event_key")
		table.String("event_type").Default("raw")
		table.String("role").Nullable()
		table.String("model").Nullable()
		table.String("tool_name").Nullable()
		table.Text("content_preview").Nullable()
		table.BigInteger("input_tokens").Default(0)
		table.BigInteger("output_tokens").Default(0)
		table.BigInteger("cache_read_tokens").Default(0)
		table.BigInteger("cache_write_tokens").Default(0)
		table.BigInteger("raw_bytes").Default(0)
		table.String("storage_driver").Default("database")
		table.JSONB("raw_payload").Nullable()
		table.String("storage_key").Nullable()
		table.BigInteger("source_offset").Default(0)
		table.Timestamp("occurred_at").UseCurrent()
		table.Timestamps()

		table.Unique("trace_session_id", "event_key")
		table.Index("trace_session_id", "sequence")
		table.Index("trace_session_id", "event_type")
		table.Index("organization_id", "occurred_at")
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "audit_logs", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("actor_user_id").Nullable().References("users").NullOnDelete()
		table.ForeignID("actor_device_id").Nullable().References("devices").NullOnDelete()
		table.String("action")
		table.String("target_type").Nullable()
		table.String("target_id").Nullable()
		table.JSONB("metadata").Default("{}")
		table.String("ip_address").Nullable()
		table.Timestamps()

		table.Index("organization_id", "created_at")
		table.Index("organization_id", "action")
	})
}
