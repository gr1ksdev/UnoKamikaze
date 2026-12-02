ALTER TABLE ranking_imports
 ADD COLUMN IF NOT EXISTS month_start date;

UPDATE ranking_imports
 SET month_start = (date_trunc('month', (created_at AT TIME ZONE 'America/Sao_Paulo')))::date
 WHERE month_start IS NULL;

ALTER TABLE ranking_imports
 ALTER COLUMN month_start SET NOT NULL;

ALTER TABLE ranking_import_entries
 ADD COLUMN IF NOT EXISTS applied_at timestamptz;

ALTER TABLE ranking_import_entries
 ADD CONSTRAINT ranking_import_entries_applied_linked_check
 CHECK (applied_at IS NULL OR (status = 'linked' AND linked_user_id IS NOT NULL));

CREATE INDEX IF NOT EXISTS ranking_imports_chat_created_idx
 ON ranking_imports(chat_id, created_at DESC);
