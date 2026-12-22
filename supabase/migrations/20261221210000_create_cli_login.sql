-- One row is one unfinished `keysy login`. The row is created when the CLI
-- starts, gets a user and a code when a signed-in user selects Authorize, and
-- is deleted when the CLI exchanges the pasted code, so each code works once.
create table public.cli_login_requests (
  id uuid primary key default gen_random_uuid(),
  -- PKCE S256 challenge. Only the CLI that started the login has the verifier.
  code_challenge text not null,
  -- The user who selected Authorize. Null until then.
  user_id uuid references public.profiles (id) on delete cascade,
  -- HMAC-SHA-256 of the pasted code. A plain hash of a short code can be guessed.
  code_hash bytea,
  -- The server rejects the request after 5 wrong codes.
  failed_attempts smallint not null default 0,
  expires_at timestamptz not null default now() + interval '10 minutes',
  constraint cli_login_requests_code_challenge_valid
    check (code_challenge ~ '^[A-Za-z0-9_-]{43}$'),
  constraint cli_login_requests_code_hash_valid
    check (length(code_hash) = 32),
  constraint cli_login_requests_authorized_complete
    check ((user_id is null) = (code_hash is null)),
  constraint cli_login_requests_failed_attempts_valid
    check (failed_attempts between 0 and 5)
);

-- One row is one signed-in CLI. The token is static: it does not change until
-- the row is deleted. Sign-out and revoke delete the row, so they work at once.
create table public.cli_tokens (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references public.profiles (id) on delete cascade,
  -- SHA-256 of the token. The token has 256 random bits, so a plain hash is
  -- safe. The CLI gets the token once and the database never stores it.
  token_hash bytea not null,
  -- Shown in the session list, such as the host name and OS.
  device_name text not null,
  created_at timestamptz not null default now(),
  -- A token expires after 30 days without use, like a web session.
  last_used_at timestamptz not null default now(),
  constraint cli_tokens_token_hash_unique
    unique (token_hash),
  constraint cli_tokens_token_hash_valid
    check (length(token_hash) = 32),
  constraint cli_tokens_device_name_valid
    check (device_name ~ '[^[:space:]]' and length(device_name) <= 100)
);

create index cli_tokens_user_id_idx on public.cli_tokens (user_id);

alter table public.cli_login_requests enable row level security;
alter table public.cli_tokens enable row level security;

-- Remove default Data API grants, including for service_role, which bypasses RLS.
revoke all on public.cli_login_requests, public.cli_tokens from anon, authenticated, service_role;

-- api calls this when a user deletes their account. That keeps the profile for
-- 30 days, so the cascades above do not run yet.
create or replace function public.revoke_all_user_sessions(target_user_id uuid)
returns void
language sql
security definer
set search_path = ''
as $$
  delete from auth.sessions as sessions where sessions.user_id = target_user_id;
  delete from public.cli_login_requests as requests where requests.user_id = target_user_id;
  delete from public.cli_tokens as tokens where tokens.user_id = target_user_id;
$$;

-- The server checks expiry on every use. These jobs only remove old rows.
select cron.schedule(
  'delete-expired-cli-login-requests',
  '15 * * * *',
  $$delete from public.cli_login_requests where expires_at < now()$$
);

select cron.schedule(
  'delete-idle-cli-tokens',
  '30 4 * * *',
  $$delete from public.cli_tokens where last_used_at < now() - interval '30 days'$$
);
