-- +goose Up
ALTER TABLE audit_events
  ADD COLUMN target text;
