package jobs

import (
	"context"
	"time"

	"go.laravel.com/queue"

	"app/services"
)

// OffloadOrganization stages an organization's inline PostgreSQL trace payloads in
// bounded chunks and kicks off the first upload pass on the background worker.
type OffloadOrganization struct {
	OrganizationID int64 `json:"organization_id"`
}

func (OffloadOrganization) JobOptions() queue.Options {
	return queue.Options{
		Timeout: 10 * time.Minute,
		Tries:   3,
		Backoff: []time.Duration{time.Minute, 2 * time.Minute},
	}
}

func (j OffloadOrganization) Handle(ctx context.Context) error {
	store := services.From(ctx).TraceStore
	if _, err := store.QueueOrganizationOffload(ctx, j.OrganizationID); err != nil {
		return err
	}
	_, err := store.DrainUploads(ctx)
	return err
}
