-- created_at becomes the audit event time. now() is the transaction start time,
-- so a writer that waits for a row lock got an earlier time than the change
-- that committed before it. clock_timestamp() is the time of the insert.
alter table public.outbox alter column created_at set default clock_timestamp();
