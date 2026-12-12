-- A folder row exists only while the folder holds secrets. Parent folders come
-- from the paths. api enforces the rules this schema does not: a folder holds
-- secrets or subfolders but not both, a value is at most 64 KB before
-- encryption, and deleting the last secret of a folder also deletes the folder.
create table public.folders (
  id uuid primary key default gen_random_uuid(),
  org_id uuid not null references public.orgs (id) on delete cascade,
  -- Segments joined by '/', with no leading or trailing '/'.
  path text not null,
  constraint folders_one_path_per_org
    unique (org_id, path),
  constraint folders_path_valid
    check (path ~ '^[a-z0-9_-]{1,64}(/[a-z0-9_-]{1,64})*$' and length(path) <= 512)
);

-- api encrypts each value with its own DEK (AES-256-GCM, AAD = org_id/id) and
-- stores the DEK wrapped by kms.
create table public.secrets (
  id uuid primary key default gen_random_uuid(),
  folder_id uuid not null references public.folders (id) on delete cascade,
  key text not null,
  value_ciphertext bytea not null,
  wrapped_dek bytea not null,
  constraint secrets_one_key_per_folder
    unique (folder_id, key),
  constraint secrets_key_valid
    check (key ~ '^[A-Z_][A-Z0-9_]{0,63}$')
);

alter table public.folders enable row level security;
alter table public.secrets enable row level security;

-- Remove default Data API grants, including for service_role, which bypasses RLS.
revoke all on public.folders, public.secrets from anon, authenticated, service_role;
