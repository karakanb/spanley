package commands

import (
	"context"
	"errors"
	"strings"

	"go.laravel.com/console"

	"app/services"
	"app/spanley"
)

// RefreshPricing fetches model prices from models.dev and re-prices stored events with them, checking every
// model rather than only those whose prices changed.
type RefreshPricing struct{}

func (*RefreshPricing) Name() string { return "pricing:refresh" }
func (*RefreshPricing) Description() string {
	return "Fetch model prices from models.dev and re-price stored sessions"
}

func (*RefreshPricing) Run(ctx context.Context, c *console.Console) error {
	res, err := spanley.SyncPricing(ctx, services.From(ctx).Pricing, 0, true)
	if errors.Is(err, spanley.ErrPricingBusy) {
		c.Warnf("A pricing sync is already running; try again once it finishes.")
		return nil
	}
	if res == nil {
		return err
	}
	if err != nil {
		c.Warnf("Could not fetch prices, used the ones at hand: %v", err)
	}
	c.Successf("Checked %d models; %d events changed cost across %d sessions.", len(res.Models), res.Events, res.Sessions)
	if len(res.Unpriced) > 0 {
		c.Warnf("models.dev has no price for: %s", strings.Join(res.Unpriced, ", "))
	}
	return nil
}
