-- A session says when it was opened, from which address, with which browser
-- and through which sign-in provider, so that its owner can tell one from
-- another. One that was open before this step says none of it.
ALTER TABLE sessions ADD COLUMN opened timestamptz;
ALTER TABLE sessions ADD COLUMN address text NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN through text NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN browser text NOT NULL DEFAULT '';
