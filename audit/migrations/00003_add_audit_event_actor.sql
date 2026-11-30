-- +goose Up
ALTER TABLE audit_events
  ADD COLUMN actor_email text NOT NULL;
