-- api writes an audit row in the same transaction as the business change.
-- Deleting an org deletes its rows. target is who or what the action was
-- done to, or null when there is none.
create table public.audit_events (
  id uuid primary key default gen_random_uuid(),
  org_id uuid not null references public.orgs (id) on delete cascade,
  occurred_at timestamptz not null default clock_timestamp(),
  action text not null,
  actor_email text not null,
  target text,
  details jsonb not null
);

create index audit_events_org_timeline_idx
  on public.audit_events (org_id, occurred_at desc, id desc);

alter table public.audit_events enable row level security;
revoke all on public.audit_events from anon, authenticated, service_role;

create or replace function public.purge_deleted_accounts()
returns void
language sql
security definer
set search_path = ''
as $$
  select from public.profiles as profiles
  where profiles.deleted_at < now() - interval '30 days'
  for update;

  select from public.orgs as orgs
  where orgs.id in (
    select members.org_id from public.members as members
    join public.profiles as profiles on profiles.id = members.user_id
    where profiles.deleted_at < now() - interval '30 days'
  )
  order by orgs.id
  for key share;

  -- Capture only deleted memberships and copy the profile email before the user is purged.
  with removed_memberships as (
    delete from public.members as members
    using public.profiles as profiles
    where profiles.id = members.user_id and profiles.deleted_at < now() - interval '30 days'
    returning members.org_id, members.role, profiles.email
  )
  insert into public.audit_events (org_id, action, actor_email, details)
  select org_id, 'member_left', email,
    jsonb_build_object('role', role, 'account_deleted', true)
  from removed_memberships;

  -- Keep the contact details before the profile is removed by cascade.
  with purged_accounts as (
    delete from auth.users as users
    using public.profiles as profiles
    where profiles.id = users.id and profiles.deleted_at < now() - interval '30 days'
    returning profiles.email, profiles.display_name
  )
  insert into public.outbox (type, payload)
  select 'email', jsonb_build_object(
    'to', email,
    'template', jsonb_build_object(
      'id', 'account-deleted',
      'variables', jsonb_build_object('DISPLAY_NAME', display_name)
    )
  )
  from purged_accounts;
$$;
