package jobs

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/services"
	"app/spanley"
)

type TraceStorage struct{}

func (TraceStorage) JobOptions() queue.Options {
	return queue.Options{Timeout: 5 * time.Minute, Tries: 2, Backoff: []time.Duration{time.Minute}}
}

func (TraceStorage) Handle(ctx context.Context) error {
	store := services.From(ctx).TraceStore
	now := time.Now().UTC()
	_, codes := db.Exec(ctx, "update device_auth_codes set status='expired',approved_token_encrypted=null where status in ('pending','approved') and expires_at<=?", now)
	_, expired := spanley.ExpireSessions(ctx, now)
	cleaned := store.CleanObjects(ctx, 1000)
	_, uploaded := store.DrainUploads(ctx)
	return errors.Join(codes, expired, cleaned, uploaded)
}
