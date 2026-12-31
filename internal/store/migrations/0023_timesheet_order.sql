-- The direction a compiled timesheet's days run in.
--
-- An instance-wide default rather than a personal preference: it is a property
-- of the document that leaves the building, not of the person who happens to
-- press the button, and a client who receives one timesheet oldest-first and
-- the next newest-first will ask which is right. Overridable per export.
--
-- 'asc' is the default because it is what every export produced before this
-- column existed.
ALTER TABLE settings ADD COLUMN timesheet_order TEXT NOT NULL DEFAULT 'asc';
