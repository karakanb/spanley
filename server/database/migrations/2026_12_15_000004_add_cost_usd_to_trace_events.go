package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addCostUSDToTraceEvents(ctx context.Context) error {
	return schema.Alter(ctx, "trace_events", func(table *schema.Blueprint) {
		table.Decimal("cost_usd", 18, 10).Default(0)
	})
}
