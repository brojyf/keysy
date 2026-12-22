-- Run as a superuser against a disposable database after applying migrations.
-- All fixtures and assertions are rolled back.
begin;

insert into auth.users (id, email) values
  ('90000000-0000-0000-0000-000000000001', 'cli@example.com'),
  ('90000000-0000-0000-0000-000000000002', 'other-cli@example.com');

do $$
declare
  table_name text;
  api_role name;
begin
  foreach table_name in array array['public.cli_login_requests', 'public.cli_tokens'] loop
    assert (select relrowsecurity from pg_class where oid = table_name::regclass),
      format('%s must enable RLS', table_name);
    foreach api_role in array array['anon', 'authenticated', 'service_role'] loop
      assert not has_table_privilege(api_role, table_name,
        'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER'),
        format('%s must have no privileges on %s', api_role, table_name);
    end loop;
  end loop;
end;
$$;

-- Login requests.
do $$
declare
  request public.cli_login_requests;
  invalid_challenge text;
  cleanup text;
begin
  insert into public.cli_login_requests (code_challenge) values (repeat('a', 43)) returning * into request;
  assert request.user_id is null and request.code_hash is null, 'A new request must not be authorized';
  assert request.failed_attempts = 0, 'A new request must have no failed attempts';
  assert request.expires_at = now() + interval '10 minutes', 'A new request must expire in 10 minutes';

  foreach invalid_challenge in array array['', repeat('a', 42), repeat('a', 44), repeat('a', 42) || '='] loop
    begin
      insert into public.cli_login_requests (code_challenge) values (invalid_challenge);
      raise exception 'Challenge % must fail', quote_literal(invalid_challenge);
    exception when check_violation then null;
    end;
  end loop;

  begin
    update public.cli_login_requests set code_hash = sha256('code') where id = request.id;
    raise exception 'A code without a user must fail';
  exception when check_violation then null;
  end;
  begin
    update public.cli_login_requests set user_id = '90000000-0000-0000-0000-000000000001' where id = request.id;
    raise exception 'A user without a code must fail';
  exception when check_violation then null;
  end;
  begin
    update public.cli_login_requests
      set user_id = '90000000-0000-0000-0000-000000000001', code_hash = '\x01' where id = request.id;
    raise exception 'A code hash that is not 32 bytes must fail';
  exception when check_violation then null;
  end;
  update public.cli_login_requests
    set user_id = '90000000-0000-0000-0000-000000000001', code_hash = sha256('code'), failed_attempts = 5
    where id = request.id;
  begin
    update public.cli_login_requests set failed_attempts = 6 where id = request.id;
    raise exception 'A sixth failed attempt must fail';
  exception when check_violation then null;
  end;

  insert into public.cli_login_requests (code_challenge, expires_at)
    values (repeat('b', 43), now() - interval '1 second');
  select command into strict cleanup from cron.job where jobname = 'delete-expired-cli-login-requests';
  execute cleanup;
  assert not exists (select from public.cli_login_requests where code_challenge = repeat('b', 43)),
    'The job must delete expired requests';
  assert exists (select from public.cli_login_requests where id = request.id),
    'The job must keep current requests';
end;
$$;

-- Tokens.
do $$
declare
  invalid_name text;
  cleanup text;
begin
  insert into public.cli_tokens (user_id, token_hash, device_name) values
    ('90000000-0000-0000-0000-000000000001', sha256('token-1'), 'laptop (macOS)'),
    ('90000000-0000-0000-0000-000000000002', sha256('token-2'), repeat('d', 100));

  begin
    insert into public.cli_tokens (user_id, token_hash, device_name)
    values ('90000000-0000-0000-0000-000000000002', sha256('token-1'), 'laptop');
    raise exception 'A repeated token hash must fail';
  exception when unique_violation then null;
  end;
  begin
    insert into public.cli_tokens (user_id, token_hash, device_name)
    values ('90000000-0000-0000-0000-000000000001', '\x01', 'laptop');
    raise exception 'A token hash that is not 32 bytes must fail';
  exception when check_violation then null;
  end;
  foreach invalid_name in array array['', '  ', repeat('d', 101)] loop
    begin
      insert into public.cli_tokens (user_id, token_hash, device_name)
      values ('90000000-0000-0000-0000-000000000001', sha256('token-3'), invalid_name);
      raise exception 'Device name % must fail', quote_literal(invalid_name);
    exception when check_violation then null;
    end;
  end loop;

  insert into public.cli_tokens (user_id, token_hash, device_name, last_used_at) values
    ('90000000-0000-0000-0000-000000000001', sha256('idle'), 'idle', now() - interval '31 days'),
    ('90000000-0000-0000-0000-000000000001', sha256('recent'), 'recent', now() - interval '29 days');
  select command into strict cleanup from cron.job where jobname = 'delete-idle-cli-tokens';
  execute cleanup;
  assert not exists (select from public.cli_tokens where device_name = 'idle'),
    'The job must delete idle tokens';
  assert exists (select from public.cli_tokens where device_name = 'recent'),
    'The job must keep tokens used in the last 30 days';
end;
$$;

-- Account deletion revokes the user's CLI access and keeps other users' tokens.
select public.revoke_all_user_sessions('90000000-0000-0000-0000-000000000001');
do $$
begin
  assert not exists (select from public.cli_tokens where user_id = '90000000-0000-0000-0000-000000000001'),
    'Revoking all sessions must delete the CLI tokens';
  assert not exists (select from public.cli_login_requests where user_id = '90000000-0000-0000-0000-000000000001'),
    'Revoking all sessions must delete authorized login requests';
  assert exists (select from public.cli_tokens where user_id = '90000000-0000-0000-0000-000000000002'),
    'Tokens of other users must remain';
  assert not has_function_privilege('anon', 'public.revoke_all_user_sessions(uuid)', 'execute')
    and not has_function_privilege('authenticated', 'public.revoke_all_user_sessions(uuid)', 'execute'),
    'Client roles must not execute the function';

  insert into public.cli_login_requests (code_challenge, user_id, code_hash)
    values (repeat('c', 43), '90000000-0000-0000-0000-000000000002', sha256('code'));
  delete from auth.users where id = '90000000-0000-0000-0000-000000000002';
  assert not exists (select from public.cli_tokens where user_id = '90000000-0000-0000-0000-000000000002')
    and not exists (select from public.cli_login_requests where user_id = '90000000-0000-0000-0000-000000000002'),
    'Deleting a user must delete their tokens and requests';
end;
$$;

-- RLS must deny direct reads even when API roles have table privileges.
insert into auth.users (id, email) values ('90000000-0000-0000-0000-000000000003', 'rls@example.com');
insert into public.cli_login_requests (code_challenge) values (repeat('d', 43));
insert into public.cli_tokens (user_id, token_hash, device_name)
  values ('90000000-0000-0000-0000-000000000003', sha256('rls'), 'laptop');
grant select on public.cli_login_requests, public.cli_tokens to anon, authenticated;

set local role anon;
do $$
begin
  assert not exists (select from public.cli_login_requests), 'Anonymous users must not read CLI login requests';
  assert not exists (select from public.cli_tokens), 'Anonymous users must not read CLI tokens';
end;
$$;

set local role authenticated;
do $$
begin
  assert not exists (select from public.cli_login_requests), 'Authenticated users must not read CLI login requests directly';
  assert not exists (select from public.cli_tokens), 'Authenticated users must not read CLI tokens directly';
end;
$$;

reset role;
rollback;
