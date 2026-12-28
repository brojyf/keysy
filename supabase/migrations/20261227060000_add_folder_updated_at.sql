alter table public.folders
  add column updated_at timestamptz not null default now();
