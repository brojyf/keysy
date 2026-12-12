-- Run as a superuser against a disposable database after applying migrations.
-- All fixtures and assertions are rolled back.
begin;

insert into public.orgs (id, name) values
  ('70000000-0000-0000-0000-000000000001', 'Secrets org'),
  ('70000000-0000-0000-0000-000000000002', 'Other org');

insert into public.folders (id, org_id, path) values
  ('71000000-0000-0000-0000-000000000001', '70000000-0000-0000-0000-000000000001', 'production/api'),
  ('71000000-0000-0000-0000-000000000002', '70000000-0000-0000-0000-000000000002', 'production/api');

insert into public.secrets (id, folder_id, key, value_ciphertext, wrapped_dek) values
  ('72000000-0000-0000-0000-000000000001', '71000000-0000-0000-0000-000000000001', 'STRIPE_KEY', '\x01', '\x02'),
  ('72000000-0000-0000-0000-000000000002', '71000000-0000-0000-0000-000000000002', 'STRIPE_KEY', '\x01', '\x02');

do $$
declare
  api_role name;
begin
  assert (select relrowsecurity from pg_class where oid = 'public.folders'::regclass),
    'Folders must enable RLS';
  assert (select relrowsecurity from pg_class where oid = 'public.secrets'::regclass),
    'Secrets must enable RLS';

  foreach api_role in array array['anon', 'authenticated', 'service_role'] loop
    assert not has_table_privilege(api_role, 'public.folders',
      'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER'),
      format('%s must have no privileges on folders', api_role);
    assert not has_table_privilege(api_role, 'public.secrets',
      'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER'),
      format('%s must have no privileges on secrets', api_role);
  end loop;

  -- Valid paths, including the longest segment and the longest path.
  insert into public.folders (org_id, path) values
    ('70000000-0000-0000-0000-000000000001', 'web'),
    ('70000000-0000-0000-0000-000000000001', 'web-1/cdn_2'),
    ('70000000-0000-0000-0000-000000000001', repeat('a', 64)),
    ('70000000-0000-0000-0000-000000000001', repeat(repeat('b', 63) || '/', 7) || repeat('b', 64));

  begin
    insert into public.folders (org_id, path)
    values ('70000000-0000-0000-0000-000000000001', 'production/api');
    raise exception 'A second folder with the same path in one org must fail';
  exception when unique_violation then null;
  end;
end;
$$;

-- Each invalid path must fail the path check.
do $$
declare
  invalid_path text;
begin
  foreach invalid_path in array array[
    '', '/web', 'web/', 'web//api', 'Web', 'web.api', 'web api',
    repeat('a', 65),
    repeat(repeat('b', 63) || '/', 8) || 'c'
  ] loop
    begin
      insert into public.folders (org_id, path)
      values ('70000000-0000-0000-0000-000000000001', invalid_path);
      raise exception 'Path % must fail', quote_literal(invalid_path);
    exception when check_violation then null;
    end;
  end loop;
end;
$$;

do $$
begin
  -- Valid keys, including the longest key.
  insert into public.secrets (id, folder_id, key, value_ciphertext, wrapped_dek) values
    ('72000000-0000-0000-0000-000000000003', '71000000-0000-0000-0000-000000000001', '_PRIVATE', '\x01', '\x02'),
    ('72000000-0000-0000-0000-000000000004', '71000000-0000-0000-0000-000000000001', 'A1', '\x01', '\x02'),
    ('72000000-0000-0000-0000-000000000005', '71000000-0000-0000-0000-000000000001', repeat('K', 64), '\x01', '\x02');

  begin
    insert into public.secrets (id, folder_id, key, value_ciphertext, wrapped_dek)
    values ('72000000-0000-0000-0000-000000000006', '71000000-0000-0000-0000-000000000001', 'STRIPE_KEY', '\x01', '\x02');
    raise exception 'A second secret with the same key in one folder must fail';
  exception when unique_violation then null;
  end;

  begin
    insert into public.secrets (id, folder_id, key, wrapped_dek)
    values ('72000000-0000-0000-0000-000000000007', '71000000-0000-0000-0000-000000000001', 'NO_VALUE', '\x02');
    raise exception 'A secret without a ciphertext must fail';
  exception when not_null_violation then null;
  end;

  begin
    insert into public.secrets (id, folder_id, key, value_ciphertext)
    values ('72000000-0000-0000-0000-000000000008', '71000000-0000-0000-0000-000000000001', 'NO_DEK', '\x01');
    raise exception 'A secret without a wrapped DEK must fail';
  exception when not_null_violation then null;
  end;

  begin
    insert into public.secrets (folder_id, key, value_ciphertext, wrapped_dek)
    values ('71000000-0000-0000-0000-000000000001', 'NO_ID', '\x01', '\x02');
    raise exception 'A secret without an id must fail';
  exception when not_null_violation then null;
  end;
end;
$$;

-- Each invalid key must fail the key check.
do $$
declare
  invalid_key text;
begin
  foreach invalid_key in array array['', '1KEY', 'api_key', 'API-KEY', 'API.KEY', 'API KEY', repeat('K', 65)] loop
    begin
      insert into public.secrets (id, folder_id, key, value_ciphertext, wrapped_dek)
      values ('72000000-0000-0000-0000-000000000009', '71000000-0000-0000-0000-000000000001', invalid_key, '\x01', '\x02');
      raise exception 'Key % must fail', quote_literal(invalid_key);
    exception when check_violation then null;
    end;
  end loop;
end;
$$;

-- Deleting a folder deletes its secrets. Deleting an org deletes its folders
-- and their secrets, and leaves other orgs alone.
do $$
declare
  web_folder_id uuid;
begin
  select id into strict web_folder_id from public.folders
    where org_id = '70000000-0000-0000-0000-000000000001' and path = 'web';
  insert into public.secrets (id, folder_id, key, value_ciphertext, wrapped_dek)
    values ('72000000-0000-0000-0000-000000000010', web_folder_id, 'WEB_KEY', '\x01', '\x02');
  delete from public.folders where id = web_folder_id;

  assert not exists (select from public.secrets
    where folder_id = web_folder_id and key = 'WEB_KEY'),
    'Deleting a folder must delete its secrets';
  assert not exists (select from public.folders where id = web_folder_id),
    'Deleting a folder must remove its row';

  delete from public.orgs where id = '70000000-0000-0000-0000-000000000001';

  assert not exists (select from public.folders
    where org_id = '70000000-0000-0000-0000-000000000001'),
    'Deleting an org must delete its folders';
  assert not exists (select from public.secrets
    where folder_id = '71000000-0000-0000-0000-000000000001'),
    'Deleting an org must delete the secrets in its folders';
  assert (select count(*) = 1 from public.secrets
    where folder_id = '71000000-0000-0000-0000-000000000002'),
    'Deleting an org must keep the secrets of other orgs';
end;
$$;

-- RLS must deny direct reads even when API roles have table privileges.
grant select on public.folders, public.secrets to anon, authenticated;

set local role anon;
do $$
begin
  assert not exists (select from public.folders), 'Anonymous users must not read folders';
  assert not exists (select from public.secrets), 'Anonymous users must not read secrets';
end;
$$;

set local role authenticated;
do $$
begin
  assert not exists (select from public.folders), 'Authenticated users must not read folders directly';
  assert not exists (select from public.secrets), 'Authenticated users must not read secrets directly';
end;
$$;

reset role;
rollback;
