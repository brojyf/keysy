select cron.unschedule('delete-expired-cli-login-requests');
select cron.unschedule('delete-idle-cli-tokens');

create or replace function public.revoke_all_user_sessions(target_user_id uuid)
returns void
language sql
security definer
set search_path = ''
as $$
  delete from auth.sessions as sessions where sessions.user_id = target_user_id;
$$;

drop table public.cli_login_requests;
drop table public.cli_tokens;
