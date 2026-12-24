-- Audit events now go to public.audit_events. The relay still uses type for the Kafka topic.
delete from public.outbox where type = 'audit';

alter table public.outbox
  drop constraint outbox_type_valid,
  add constraint outbox_type_valid check (type = 'email');
