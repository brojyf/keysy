-- +goose Up
-- NULL means the system made the change, such as an account purge.
ALTER TABLE audit_events
  ADD COLUMN actor_email text;
