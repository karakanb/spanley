package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createOrganizationsAndTeamsTables(ctx context.Context) error {
	if err := schema.Create(ctx, "organizations", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("slug").Unique()
		table.String("domain").Nullable().Index()
		table.String("plan").Default("self_hosted")
		table.String("trace_storage_driver").Default("database")
		table.Integer("retention_days").Default(90)
		table.JSONB("settings").Default("{}")
		table.Timestamps()
	}); err != nil {
		return err
	}

	if err := schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("password").Nullable().Change()
		table.String("avatar_url").Nullable()
		table.String("provider").Nullable()
		table.String("provider_id").Nullable()
		table.ForeignID("current_organization_id").Nullable().References("organizations").NullOnDelete()
		table.Boolean("is_super_admin").Default(false)
		table.Timestamp("last_active_at").Nullable()

		table.Unique("provider", "provider_id")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "organization_members", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("role").Default("member")
		table.String("department").Nullable()
		table.String("title").Nullable()
		table.String("external_id").Nullable()
		table.Timestamp("joined_at").UseCurrent()
		table.Timestamps()

		table.Unique("organization_id", "user_id")
		table.Index("organization_id", "role")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "teams", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.String("slug")
		table.Text("description").Nullable()
		table.String("external_id").Nullable()
		table.Timestamps()

		table.Unique("organization_id", "slug")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "team_members", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("role").Default("member")
		table.Timestamps()

		table.Unique("team_id", "user_id")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "organization_invitations", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("team_id").Nullable().Constrained().NullOnDelete()
		table.ForeignID("invited_by_user_id").Nullable().References("users").NullOnDelete()
		table.String("email")
		table.String("role").Default("member")
		table.String("token").Unique()
		table.Timestamp("expires_at")
		table.Timestamp("accepted_at").Nullable()
		table.Timestamps()

		table.Index("organization_id", "email")
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "google_workspace_connections", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Unique().Constrained().CascadeOnDelete()
		table.String("domain")
		table.String("client_id").Nullable()
		table.Text("client_secret_encrypted").Nullable()
		table.Text("service_account_json_encrypted").Nullable()
		table.String("admin_email").Nullable()
		table.Boolean("auto_provision_users").Default(true)
		table.Boolean("auto_sync_groups").Default(true)
		table.String("default_role").Default("member")
		table.String("sync_status").Default("idle")
		table.Timestamp("last_synced_at").Nullable()
		table.JSONB("last_sync_summary").Nullable()
		table.Text("last_error").Nullable()
		table.Timestamps()
	})
}
