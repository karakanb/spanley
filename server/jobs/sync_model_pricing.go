package jobs

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/queue"

	"app/services"
	"app/spanley"
)

// SyncModelPricing fetches model prices from models.dev and re-prices stored events whose prices changed.
type SyncModelPricing struct{}

// A re-price of a large history outlasts the default minute; each attempt resumes where the last one stopped.
func (SyncModelPricing) JobOptions() queue.Options {
	return queue.Options{
		Tries:   3,
		Backoff: []time.Duration{time.Minute, 10 * time.Minute},
		Timeout: 30 * time.Minute,
	}
}

func (SyncModelPricing) Handle(ctx context.Context) error {
	_, err := spanley.SyncPricing(ctx, services.From(ctx).Pricing, 0, false)
	if errors.Is(err, spanley.ErrPricingBusy) {
		return nil
	}
	return err
}
