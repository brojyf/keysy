-- +goose Up
ALTER TABLE audit_events
  ADD COLUMN occurred_at timestamptz NOT NULL,
  ADD COLUMN action text NOT NULL,
  ADD COLUMN details jsonb NOT NULL;

CREATE INDEX audit_events_org_timeline_idx
  ON audit_events (org_id, occurred_at DESC, event_id DESC);
