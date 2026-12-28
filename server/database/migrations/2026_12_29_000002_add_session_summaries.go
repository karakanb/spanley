package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func addSessionSummaries(ctx context.Context) error {
	if err := schema.Create(ctx, "summary_settings", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Unique().Constrained().CascadeOnDelete()
		table.Boolean("enabled").Default(false)
		table.String("provider")
		table.String("model").Nullable()
		table.Text("api_key").Nullable()
		table.Integer("daily_limit").Default(200)
		table.Integer("backfill_days").Default(0)
		table.Timestamp("enabled_at").Nullable()
		table.Date("used_on").Nullable()
		table.Integer("used_today").Default(0)
		table.Text("last_error").Nullable()
		table.Timestamp("last_error_at").Nullable()
		table.Timestamps()
	}); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `alter table trace_sessions
		add column summary_title text,
		add column summary text,
		add column summary_outcome text,
		add column summary_model text,
		add column summarized_at timestamp,
		add column summary_event_count bigint,
		add column summary_attempted_at timestamp`)
	return err
}
