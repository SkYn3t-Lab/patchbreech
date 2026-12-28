-- A job or a policy names who is told when a run of it starts and ends:
-- accounts, sent mail, and webhooks, called. tell_base is the portal's
-- address for the links, outbox the mail that still waits, and tell_problem
-- why the last of it could not be sent. co_owners are accounts that may run,
-- approve, skip, turn on and off this one job without the permission to do
-- so to every job. What was made before this step names nobody.
ALTER TABLE jobs ADD COLUMN tell_accounts text[] NOT NULL DEFAULT '{}';
ALTER TABLE jobs ADD COLUMN tell_webhooks text[] NOT NULL DEFAULT '{}';
ALTER TABLE jobs ADD COLUMN tell_base text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN outbox jsonb NOT NULL DEFAULT '[]';
ALTER TABLE jobs ADD COLUMN tell_problem text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN co_owners text[] NOT NULL DEFAULT '{}';
