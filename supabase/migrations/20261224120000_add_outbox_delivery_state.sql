alter table public.outbox
  add column attempts integer not null default 0,
  add column next_attempt_at timestamptz not null default clock_timestamp(),
  add column failed_at timestamptz,
  add column failure_reason text,
  add constraint outbox_failure_complete
    check ((failed_at is null) = (failure_reason is null));
