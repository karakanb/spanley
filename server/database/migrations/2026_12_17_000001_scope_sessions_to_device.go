package migrations

import (
	"context"
	"go.laravel.com/db"
)

// Postgres truncates generated identifiers at 63 bytes. Look up the old
// uniqueness rule by its ordered columns instead of guessing its name.
func scopeSessionsToDevice(ctx context.Context) error {
	_, err := db.Exec(ctx, `do $$
declare old_rule record;
begin
  create unique index trace_sessions_device_identity
    on trace_sessions (organization_id,device_id,agent_type,external_session_id);
  select i.indexrelid::regclass as idx, c.conname into strict old_rule
  from pg_index i left join pg_constraint c on c.conindid=i.indexrelid and c.contype='u'
  where i.indrelid='trace_sessions'::regclass and i.indisunique
    and (select array_agg(a.attname::text order by k.n)
         from unnest(i.indkey) with ordinality k(attnum,n)
         join pg_attribute a on a.attrelid=i.indrelid and a.attnum=k.attnum)
         =array['organization_id','agent_type','external_session_id'];
  if old_rule.conname is null then
    execute format('drop index %s',old_rule.idx);
  else
    execute format('alter table trace_sessions drop constraint %I',old_rule.conname);
  end if;
end $$`)
	return err
}
