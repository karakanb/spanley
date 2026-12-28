package jobs

import (
	"context"
	"time"

	"go.laravel.com/queue"

	"app/services"
)

// SummarizeSessions writes summaries for sessions that have gone quiet, where an admin turned them on.
type SummarizeSessions struct{}

// The worker runs one job at a time and uploads traces every minute, so each run is short and the next one
// carries on where it stopped.
const summaryBudget = 45 * time.Second

func (SummarizeSessions) JobOptions() queue.Options {
	return queue.Options{Timeout: 2 * time.Minute, Tries: 1, UniqueFor: 10 * time.Minute}
}

func (SummarizeSessions) Handle(ctx context.Context) error {
	return services.From(ctx).Summaries.Run(ctx, summaryBudget)
}
