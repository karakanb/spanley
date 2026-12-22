package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Members added only to own devices and sessions have no access to the workspace.
func addLoginDisabledToOrganizationMembers(ctx context.Context) error {
	_, err := db.Exec(ctx, "alter table organization_members add column login_disabled boolean not null default false")
	return err
}
