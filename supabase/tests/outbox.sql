-- Run as a superuser against a disposable database after applying migrations.
-- All fixtures and assertions are rolled back.
begin;

do $$
declare
  email_event public.outbox;
begin
  assert (select array_agg(attname::text order by attnum)
      = array['event_id', 'type', 'payload', 'created_at', 'attempts', 'next_attempt_at', 'failed_at', 'failure_reason']
    from pg_attribute where attrelid = 'public.outbox'::regclass and attnum > 0 and not attisdropped),
    'The outbox must contain only the event and its delivery state';
  assert (select relrowsecurity from pg_class where oid = 'public.outbox'::regclass),
    'The outbox must enable RLS';

  insert into public.outbox (type, payload)
  values ('email', '{"to": "ada@example.com", "template": {"id": "deletion-cancelled", "variables": {"DISPLAY_NAME": "Ada"}}}')
  returning * into email_event;
  assert email_event.event_id is not null, 'The database must generate event_id';
  assert email_event.created_at is not null, 'The database must set created_at';
  assert email_event.attempts = 0, 'A new email must have no attempts';
  assert email_event.next_attempt_at <= clock_timestamp(), 'A new email must be due at once';
  assert email_event.failed_at is null and email_event.failure_reason is null, 'A new email must not be failed';

  update public.outbox set failed_at = clock_timestamp(), failure_reason = 'validation_error'
  where event_id = email_event.event_id;

  begin
    update public.outbox set failure_reason = null where event_id = email_event.event_id;
    raise exception 'A failed email without a reason must fail';
  exception when check_violation then null;
  end;

  begin
    update public.outbox set failed_at = null where event_id = email_event.event_id;
    raise exception 'A reason without a failure time must fail';
  exception when check_violation then null;
  end;

  update public.outbox set failed_at = null, failure_reason = null
  where event_id = email_event.event_id;

  begin
    insert into public.outbox (type, payload) values ('audit', '{"action": "joined"}');
    raise exception 'The audit type must fail';
  exception when check_violation then null;
  end;

  begin
    insert into public.outbox (type, payload) values ('webhook', '{}');
    raise exception 'An unknown type must fail';
  exception when check_violation then null;
  end;

  begin
    insert into public.outbox (type) values ('email');
    raise exception 'A missing payload must fail';
  exception when not_null_violation then null;
  end;

  begin
    insert into public.outbox (type, payload) values ('email', '{"to": ');
    raise exception 'Invalid JSON must fail';
  exception when invalid_text_representation then null;
  end;
end;
$$;

-- RLS must deny direct reads even when API roles have table privileges.
grant select on public.outbox to anon, authenticated;

set local role anon;
do $$
begin
  assert not exists (select from public.outbox),
    'Anonymous users must not read the outbox';
end;
$$;

set local role authenticated;
do $$
begin
  assert not exists (select from public.outbox),
    'Authenticated users must not read the outbox directly';
end;
$$;

reset role;

create role outbox_test_api nologin bypassrls;
grant insert on public.outbox to outbox_test_api;

set local role outbox_test_api;
insert into public.outbox (type, payload)
values ('email', '{"to": "lin@example.com", "template": {"id": "account-deleted", "variables": {"DISPLAY_NAME": "Lin"}}}');

reset role;

create role outbox_test_notify nologin bypassrls;
grant select, update, delete on public.outbox to outbox_test_notify;

set local role outbox_test_notify;
do $$
declare
  claimed public.outbox;
begin
  update public.outbox set attempts = attempts + 1
  where event_id = (select event_id from public.outbox where payload ->> 'to' = 'lin@example.com' for update skip locked)
  returning * into claimed;
  assert claimed.attempts = 1, 'The notify role must claim outbox rows';

  delete from public.outbox where event_id = claimed.event_id;
  assert not exists (select from public.outbox where event_id = claimed.event_id),
    'The notify role must delete sent outbox rows';

  begin
    insert into public.outbox (type, payload) values ('email', '{}');
    raise exception 'The notify role must not queue emails';
  exception when insufficient_privilege then null;
  end;
end;
$$;

reset role;

rollback;
