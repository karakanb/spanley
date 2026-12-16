package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDevicesAndAuthTables(ctx context.Context) error {
	if err := schema.Create(ctx, "enrollment_tokens", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("created_by_user_id").Nullable().References("users").NullOnDelete()
		table.ForeignID("team_id").Nullable().Constrained().NullOnDelete()
		table.String("name")
		table.String("token_prefix")
		table.String("token_hash").Unique()
		table.JSONB("scopes").Default(`["ingest:write","config:read"]`)
		table.Integer("max_uses").Nullable()
		table.Integer("uses_count").Default(0)
		table.Timestamp("expires_at").Nullable()
		table.Timestamp("revoked_at").Nullable()
		table.Timestamps()

		table.Index("organization_id", "revoked_at")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "device_auth_codes", func(table *schema.Blueprint) {
		table.ID()
		table.String("device_code_hash").Unique()
		table.String("user_code").Unique()
		table.ForeignID("organization_id").Nullable().Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.String("hostname")
		table.String("os")
		table.String("arch")
		table.String("os_username").Default("")
		table.String("git_email").Nullable()
		table.String("daemon_version").Default("0.1.0")
		table.JSONB("requested_scopes").Default(`["ingest:write","config:read"]`)
		table.String("status").Default("pending")
		table.Text("approved_token_encrypted").Nullable()
		table.ForeignID("device_id").Nullable()
		table.Timestamp("expires_at")
		table.Timestamp("approved_at").Nullable()
		table.Timestamps()

		table.Index("status", "expires_at")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "devices", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.ForeignID("enrollment_token_id").Nullable().Constrained().NullOnDelete()
		table.String("name")
		table.String("hostname")
		table.String("os")
		table.String("arch")
		table.String("os_username").Default("")
		table.String("git_email").Nullable()
		table.String("daemon_version").Default("0.1.0")
		table.String("token_prefix")
		table.String("token_hash").Unique()
		table.JSONB("scopes").Default(`["ingest:write","config:read"]`)
		table.String("status").Default("active")
		table.JSONB("watched_agents").Default(`["claude_code","claude_cowork","antigravity","codex","opencode"]`)
		table.JSONB("remote_config").Default(`{"sync_interval_seconds":15,"redact_secrets":true,"allow_remote_commands":true}`)
		table.Timestamp("last_seen_at").Nullable()
		table.String("last_ip").Nullable()
		table.BigInteger("total_sessions").Default(0)
		table.BigInteger("total_events").Default(0)
		table.BigInteger("total_bytes").Default(0)
		table.Timestamps()

		table.Index("organization_id", "status")
		table.Index("organization_id", "user_id")
		table.Index("organization_id", "last_seen_at")
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "device_commands", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("organization_id").Constrained().CascadeOnDelete()
		table.ForeignID("device_id").Constrained().CascadeOnDelete()
		table.ForeignID("issued_by_user_id").Nullable().References("users").NullOnDelete()
		table.String("command_type")
		table.JSONB("payload").Default("{}")
		table.String("required_scope").Default("command:exec")
		table.String("status").Default("pending")
		table.Text("output").Nullable()
		table.Integer("exit_code").Nullable()
		table.Timestamp("dispatched_at").Nullable()
		table.Timestamp("completed_at").Nullable()
		table.Timestamps()

		table.Index("device_id", "status")
		table.Index("organization_id", "created_at")
	})
}
