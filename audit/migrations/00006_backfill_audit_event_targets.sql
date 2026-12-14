-- +goose Up
UPDATE audit_events
SET target = details->>'member_email',
    details = details - 'member_email'
WHERE action IN ('member_removed', 'member_role_changed', 'owner_transferred')
  AND target IS NULL
  AND details ? 'member_email';

UPDATE audit_events
SET target = actor_email,
    actor_email = details->>'invited_by_email',
    details = details - 'invited_by_email'
WHERE action = 'member_joined'
  AND target IS NULL
  AND details ? 'invited_by_email';

UPDATE audit_events
SET target = details->>'folder',
    details = details - 'folder'
WHERE action = 'secrets_updated'
  AND target IS NULL
  AND details ? 'folder';
