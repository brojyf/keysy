alter table public.secrets
  add column note text not null default '' constraint secrets_note_length check (char_length(note) <= 60),
  add column expires_on date;
