-- Run as a superuser against a disposable database after applying migrations.
-- All fixtures and assertions are rolled back.
begin;

insert into public.orgs (id, name) values
  ('80000000-0000-0000-0000-000000000001', 'Audit org'),
  ('80000000-0000-0000-0000-000000000002', 'Other audit org');

do $$
declare
  audit_event public.audit_events;
  api_role name;
begin
  assert (select array_agg(attname::text order by attnum)
      = array['id', 'org_id', 'occurred_at', 'action', 'actor_email', 'target', 'details']
    from pg_attribute where attrelid = 'public.audit_events'::regclass and attnum > 0 and not attisdropped),
    'Audit events must have the expected columns in order';
  assert (select relrowsecurity from pg_class where oid = 'public.audit_events'::regclass),
    'Audit events must enable RLS';
  foreach api_role in array array['anon', 'authenticated', 'service_role'] loop
    assert not has_table_privilege(api_role, 'public.audit_events',
      'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER'),
      format('%s must have no privileges on audit events', api_role);
  end loop;

  insert into public.audit_events (org_id, action, actor_email, details)
  values ('80000000-0000-0000-0000-000000000001', 'created', 'actor@example.com', '{}')
  returning * into audit_event;
  assert audit_event.id is not null and audit_event.occurred_at is not null,
    'The database must set id and occurred_at';
  assert audit_event.target is null, 'Target may be null';

  begin
    insert into public.audit_events (action, actor_email, details) values ('created', 'actor@example.com', '{}');
    raise exception 'A missing org_id must fail';
  exception when not_null_violation then null;
  end;
  begin
    insert into public.audit_events (org_id, actor_email, details) values ('80000000-0000-0000-0000-000000000001', 'actor@example.com', '{}');
    raise exception 'A missing action must fail';
  exception when not_null_violation then null;
  end;
  begin
    insert into public.audit_events (org_id, action, details) values ('80000000-0000-0000-0000-000000000001', 'created', '{}');
    raise exception 'A missing actor_email must fail';
  exception when not_null_violation then null;
  end;
  begin
    insert into public.audit_events (org_id, action, actor_email) values ('80000000-0000-0000-0000-000000000001', 'created', 'actor@example.com');
    raise exception 'Missing details must fail';
  exception when not_null_violation then null;
  end;
  begin
    insert into public.audit_events (org_id, action, actor_email, details)
    values ('80000000-0000-0000-0000-000000000099', 'created', 'actor@example.com', '{}');
    raise exception 'An unknown org must fail';
  exception when foreign_key_violation then null;
  end;
end;
$$;

grant select on public.audit_events to anon, authenticated;
set local role anon;
do $$
begin
  assert not exists (select from public.audit_events), 'Anonymous users must not read audit events';
end;
$$;
set local role authenticated;
do $$
begin
  assert not exists (select from public.audit_events), 'Authenticated users must not read audit events';
end;
$$;
reset role;

create role audit_events_test_api nologin bypassrls;
grant select, insert on public.audit_events to audit_events_test_api;
set local role audit_events_test_api;
do $$
begin
  insert into public.audit_events (org_id, action, actor_email, target, details)
  values ('80000000-0000-0000-0000-000000000002', 'created', 'actor@example.com', 'resource', '{}');
  assert (select count(*) = 2 from public.audit_events), 'The api role must read audit events';
  begin
    update public.audit_events set action = 'changed';
    raise exception 'The api role must not update audit events';
  exception when insufficient_privilege then null;
  end;
  begin
    delete from public.audit_events;
    raise exception 'The api role must not delete audit events';
  exception when insufficient_privilege then null;
  end;
end;
$$;
reset role;

delete from public.orgs where id = '80000000-0000-0000-0000-000000000001';
do $$
begin
  assert not exists (select from public.audit_events where org_id = '80000000-0000-0000-0000-000000000001'),
    'Deleting an org must delete its audit events';
  assert (select count(*) = 1 from public.audit_events where org_id = '80000000-0000-0000-0000-000000000002'),
    'Deleting an org must keep other orgs audit events';
end;
$$;

rollback;
