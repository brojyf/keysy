-- Run as a superuser against a disposable database after applying migrations.
-- All fixtures and assertions are rolled back.
begin;

insert into public.orgs (id, name) values
  ('61000000-0000-0000-0000-000000000001', 'Purge org'),
  ('61000000-0000-0000-0000-000000000002', 'Second purge org');

insert into auth.users (id, email) values
  ('62000000-0000-0000-0000-000000000001', 'purged@example.com'),
  ('62000000-0000-0000-0000-000000000002', 'inside-window@example.com'),
  ('62000000-0000-0000-0000-000000000003', 'never-deleted@example.com'),
  ('62000000-0000-0000-0000-000000000004', 'cancelled@example.com'),
  ('62000000-0000-0000-0000-000000000005', 'no-org@example.com');

update public.profiles set deleted_at = now() - interval '31 days', display_name = 'Purged Member'
where id = '62000000-0000-0000-0000-000000000001';
update public.profiles set deleted_at = now() - interval '31 days', display_name = 'Purged Nonmember'
where id = '62000000-0000-0000-0000-000000000005';
update public.profiles set deleted_at = now() - interval '30 days' + interval '1 second'
where id = '62000000-0000-0000-0000-000000000002';
update public.profiles set deleted_at = now() - interval '31 days'
where id = '62000000-0000-0000-0000-000000000004';
update public.profiles set deleted_at = null
where id = '62000000-0000-0000-0000-000000000004';

insert into public.members (org_id, user_id, role) values
  ('61000000-0000-0000-0000-000000000001', '62000000-0000-0000-0000-000000000001', 'developer'),
  ('61000000-0000-0000-0000-000000000002', '62000000-0000-0000-0000-000000000001', 'admin'),
  ('61000000-0000-0000-0000-000000000001', '62000000-0000-0000-0000-000000000002', 'admin'),
  ('61000000-0000-0000-0000-000000000001', '62000000-0000-0000-0000-000000000003', 'developer'),
  ('61000000-0000-0000-0000-000000000001', '62000000-0000-0000-0000-000000000004', 'developer');

insert into auth.sessions (id, user_id) values
  ('63000000-0000-0000-0000-000000000001', '62000000-0000-0000-0000-000000000001'),
  ('63000000-0000-0000-0000-000000000002', '62000000-0000-0000-0000-000000000002'),
  ('63000000-0000-0000-0000-000000000003', '62000000-0000-0000-0000-000000000003'),
  ('63000000-0000-0000-0000-000000000004', '62000000-0000-0000-0000-000000000004');

insert into public.invitations (org_id, email, role, started_at, invited_by_email) values
  ('61000000-0000-0000-0000-000000000001', 'purged@example.com', 'developer', now(), 'owner@example.com');

select public.purge_deleted_accounts();

do $$
begin
  assert not exists (select from auth.users where id = '62000000-0000-0000-0000-000000000001'),
    'Accounts deleted for more than 30 days must be purged';
  assert not exists (select from public.profiles where id = '62000000-0000-0000-0000-000000000001'),
    'Purging an account must cascade to its profile';
  assert not exists (select from public.members where user_id = '62000000-0000-0000-0000-000000000001'),
    'Purging an account must delete its memberships';
  assert not exists (select from auth.sessions where user_id = '62000000-0000-0000-0000-000000000001'),
    'Purging an account must cascade to its sessions';
  assert (select count(*) = 2 from public.audit_events),
    'Purging an account must write one audit event per removed membership';
  assert (
    select jsonb_agg(jsonb_build_object(
      'org_id', org_id, 'action', action, 'actor_email', actor_email,
      'target', target, 'details', details) order by org_id) = '[
      {"org_id": "61000000-0000-0000-0000-000000000001", "action": "member_left", "actor_email": "purged@example.com", "target": null, "details": {"role": "developer", "account_deleted": true}},
      {"org_id": "61000000-0000-0000-0000-000000000002", "action": "member_left", "actor_email": "purged@example.com", "target": null, "details": {"role": "admin", "account_deleted": true}}
    ]'::jsonb
    from public.audit_events
  ), 'Both orgs must receive the account deletion audit event';
  assert not exists (select from public.outbox where type = 'audit'),
    'Purging must not write audit events to the outbox';

  assert not exists (select from auth.users where id = '62000000-0000-0000-0000-000000000005'),
    'Purging must delete expired accounts without memberships';
  assert (
    select jsonb_agg(payload order by payload ->> 'to') = '[
      {"to": "no-org@example.com", "template": {"id": "account-deleted", "variables": {"DISPLAY_NAME": "Purged Nonmember"}}},
      {"to": "purged@example.com", "template": {"id": "account-deleted", "variables": {"DISPLAY_NAME": "Purged Member"}}}
    ]'::jsonb
    from public.outbox where type = 'email'
  ), 'The purge must queue one email per purged account with its profile email and display name';

  assert (select count(*) = 3 from auth.users where id in (
    '62000000-0000-0000-0000-000000000002',
    '62000000-0000-0000-0000-000000000003',
    '62000000-0000-0000-0000-000000000004')),
    'Accounts inside the window, never deleted, or cancelled must remain';
  assert (select count(*) = 3 from public.profiles where id in (
    '62000000-0000-0000-0000-000000000002',
    '62000000-0000-0000-0000-000000000003',
    '62000000-0000-0000-0000-000000000004')),
    'Every kept account must keep its profile';
  assert (select count(*) = 3 from public.members where user_id in (
    '62000000-0000-0000-0000-000000000002',
    '62000000-0000-0000-0000-000000000003',
    '62000000-0000-0000-0000-000000000004')),
    'Every kept account must keep its membership';
  assert (select count(*) = 3 from auth.sessions where user_id in (
    '62000000-0000-0000-0000-000000000002',
    '62000000-0000-0000-0000-000000000003',
    '62000000-0000-0000-0000-000000000004')),
    'Every kept account must keep its sessions';
  assert exists (select from public.orgs where id = '61000000-0000-0000-0000-000000000001'),
    'Purging an account must keep its org';
  assert exists (select from public.invitations where email = 'purged@example.com'),
    'Purging an account must keep invitations for its email';
  assert exists (select from cron.job where jobname = 'purge-deleted-accounts'
      and schedule = '0 3 * * *' and command = 'select public.purge_deleted_accounts()'),
    'Account purging must run daily at 03:00 UTC';
  assert not has_function_privilege('anon', 'public.purge_deleted_accounts()', 'execute')
    and not has_function_privilege('authenticated', 'public.purge_deleted_accounts()', 'execute'),
    'Client roles must not execute account purging';
end;
$$;

select public.purge_deleted_accounts();

do $$
begin
  assert (select count(*) = 2 from public.audit_events),
    'Running the purge again must not write duplicate audit events';
  assert not exists (select from public.outbox where type = 'audit'),
    'Running the purge again must not write audit events to the outbox';
  assert (select count(*) = 2 from public.outbox where type = 'email'),
    'Running the purge again must not write duplicate email events';
end;
$$;

rollback;
