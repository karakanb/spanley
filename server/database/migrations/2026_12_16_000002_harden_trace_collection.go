package migrations

import (
	"context"
	"fmt"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
)

func hardenTraceCollection(ctx context.Context) error {
	for _, stmt := range []string{
		"alter table trace_events add column payload_digest text not null default '', add column offload_pending boolean not null default false",
		"create index trace_events_offload_queue on trace_events (id) where offload_pending",
		"create table trace_object_cleanup (storage_key text primary key, retry_at timestamptz not null default now())",
		`create function spanley_enqueue_cleanup() returns trigger language plpgsql as $$
 begin
 if old.storage_key is not null and (tg_op='DELETE' or new.storage_key is distinct from old.storage_key) then
 insert into trace_object_cleanup(storage_key) values(old.storage_key) on conflict do nothing;
 end if;
 return null;
 end $$`,
		"create trigger trace_cleanup after delete or update of storage_key on trace_events for each row execute function spanley_enqueue_cleanup()",
		"create index trace_object_cleanup_due on trace_object_cleanup (retry_at)",
		"alter table organization_invitations add column verification_hash text, add column verification_expires_at timestamp",
		"alter table teams add constraint teams_org_pair unique (organization_id,id)",
		"delete from team_members m using teams t where m.team_id=t.id and not exists (select 1 from organization_members om where om.user_id=m.user_id and om.organization_id=t.organization_id)",
		"alter table team_members add column organization_id bigint, add column directory_managed boolean not null default false",
		"update team_members m set organization_id=t.organization_id from teams t where t.id=m.team_id",
		"alter table team_members alter column organization_id set not null, add foreign key(organization_id,user_id) references organization_members(organization_id,user_id) on delete cascade, add foreign key(organization_id,team_id) references teams(organization_id,id) on delete cascade",
		"create table organization_removals (organization_id bigint references organizations on delete cascade,user_id bigint references users on delete cascade, primary key(organization_id,user_id))",
		// Existing one-time handoffs were stored as plaintext. Require fresh approval.
		"update devices set status='revoked' where id in (select device_id from device_auth_codes where status='approved' and approved_token_encrypted is not null)",
		"update device_auth_codes set approved_token_encrypted=null,status='expired' where approved_token_encrypted is not null",
		// Password registration used to set this flag without verifying the mailbox.
		"update users set email_verified_at=null where password is not null and provider_id is null",
	} {
		if _, err := db.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	for _, table := range []string{"organization_invitations", "enrollment_tokens", "trace_sessions"} {
		if _, err := db.Exec(ctx, fmt.Sprintf("update %s x set team_id=null where team_id is not null and not exists(select 1 from teams t where t.id=x.team_id and t.organization_id=x.organization_id)", table)); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, fmt.Sprintf("alter table %s add foreign key(organization_id,team_id) references teams(organization_id,id) on delete set null (team_id)", table)); err != nil {
			return err
		}
	}
	for _, column := range []string{"client_secret_encrypted", "service_account_json_encrypted"} {
		rows, err := db.Select[struct {
			ID     int64
			Secret string
		}](ctx, "select id,"+column+" as secret from google_workspace_connections where "+column+" is not null")
		if err != nil {
			return err
		}
		for _, row := range rows {
			encrypted, err := crypt.EncryptString(ctx, row.Secret)
			if err != nil {
				return err
			}
			if _, err = db.Table("google_workspace_connections").WhereEq("id", row.ID).Update(ctx, db.Values{column: encrypted}); err != nil {
				return err
			}
		}
	}
	return nil
}
