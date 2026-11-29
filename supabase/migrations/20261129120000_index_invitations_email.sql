-- The inbox looks up invitations by email across all orgs. The unique index
-- starts with org_id, so it cannot narrow that search.
create index invitations_email_idx on public.invitations (email);
