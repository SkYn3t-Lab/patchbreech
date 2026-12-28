-- How long a device waited for each security fix: from the first report that
-- named it to the first that no longer did. A newer version of the same
-- package that is out before the first was installed does not begin the wait
-- anew. What waits when this step is taken is entered as it stands.
CREATE TABLE fixes (
	device_id text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
	provider  text NOT NULL,
	name      text NOT NULL,
	severity  text NOT NULL,
	cves      text[] NOT NULL,
	opened    timestamptz NOT NULL,
	closed    timestamptz
);
CREATE UNIQUE INDEX fixes_open ON fixes (device_id, provider, name) WHERE closed IS NULL;
CREATE INDEX fixes_device ON fixes (device_id);
CREATE INDEX fixes_closed ON fixes (closed);
INSERT INTO fixes (device_id, provider, name, severity, cves, opened)
SELECT DISTINCT ON (device_id, provider, name) device_id, provider, name, severity, cves, coalesce(first_seen, now())
FROM device_updates WHERE security_fix ORDER BY device_id, provider, name, first_seen NULLS LAST;

-- A tag says how important the devices that carry it are, and may give their
-- security fixes deadlines of their own, in days; zero is the portal's own.
ALTER TABLE tags ADD COLUMN importance text NOT NULL DEFAULT '';
ALTER TABLE tags ADD COLUMN days_exploited bigint NOT NULL DEFAULT 0;
ALTER TABLE tags ADD COLUMN days_critical bigint NOT NULL DEFAULT 0;
ALTER TABLE tags ADD COLUMN days_high bigint NOT NULL DEFAULT 0;
ALTER TABLE tags ADD COLUMN days_medium bigint NOT NULL DEFAULT 0;
ALTER TABLE tags ADD COLUMN days_low bigint NOT NULL DEFAULT 0;

-- When a hold is to be looked at again.
ALTER TABLE holds ADD COLUMN review timestamptz;
