-- Jobs that roll out in larger steps, wait for an earlier job, take in
-- devices that come later, spread their start times, download ahead, warn a
-- person before a restart and limit how much one run changes. What was made
-- before this step does none of it.
ALTER TABLE jobs ADD COLUMN step_first bigint NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN step_share bigint NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN step_wait bigint NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN after_job text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN after_percent bigint NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN take_until timestamptz;
ALTER TABLE jobs ADD COLUMN spread boolean NOT NULL DEFAULT false;
ALTER TABLE jobs ADD COLUMN ahead_hours bigint NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN warn_minutes bigint NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN defers bigint NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN choose_most bigint NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN not_before timestamptz;
ALTER TABLE runs ADD COLUMN warn_minutes bigint NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN defers bigint NOT NULL DEFAULT 0;
