create or replace function public.delete_idle_sessions()
returns void
language sql
security definer
set search_path = ''
as $$
  select from public.profiles as profiles
  where profiles.id in (
    select sessions.user_id from auth.sessions as sessions
    where coalesce(sessions.refreshed_at at time zone 'UTC', sessions.created_at)
      < now() - interval '30 days'
  )
  order by profiles.id
  for key share;

  delete from auth.sessions as sessions
  where coalesce(sessions.refreshed_at at time zone 'UTC', sessions.created_at)
    < now() - interval '30 days';
$$;

select cron.alter_job(
  (select jobid from cron.job where jobname = 'delete-old-invitations'),
  command := $$with locked_orgs as materialized (
    select orgs.id from public.orgs as orgs
    where orgs.id in (
      select invitations.org_id from public.invitations as invitations
      where invitations.started_at < now() - interval '37 days'
    )
    order by orgs.id
    for key share
  )
  delete from public.invitations as invitations
  using locked_orgs
  where invitations.org_id = locked_orgs.id
    and invitations.started_at < now() - interval '37 days'$$
);
