-- A job on many devices can wait for somebody other than who made it. So a
-- job says who made or last changed it and when, who asked for the run that
-- waits, and who approved what it did then; a script says who last changed
-- it. What was made before this step says nobody.
ALTER TABLE jobs ADD COLUMN made_by text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN changed timestamptz;
ALTER TABLE jobs ADD COLUMN asked_by text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN approved text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN approved_by text NOT NULL DEFAULT '';
ALTER TABLE scripts ADD COLUMN changed_by text NOT NULL DEFAULT '';
