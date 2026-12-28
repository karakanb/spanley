package migrations

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

func addTwoFactorAndAPITokens(ctx context.Context) error {
	if _, err := db.Exec(ctx, "alter table users add column two_factor text"); err != nil {
		return err
	}
	if err := auth.CreateTokensTable(ctx); err != nil {
		return err
	}
	// A token reads one organization, whichever one its owner is looking at in the browser.
	_, err := db.Exec(ctx, "alter table personal_access_tokens add column organization_id bigint references organizations(id) on delete cascade")
	return err
}
