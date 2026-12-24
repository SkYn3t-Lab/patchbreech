-- A hold can be a limit: it holds an update only while its new version is
-- above the one that something has on one device.
--
-- limit_version is what that was at when the device last reported, kept so
-- that a portal that has just started holds what it held before.
ALTER TABLE holds ADD COLUMN limit_name text NOT NULL DEFAULT '';
ALTER TABLE holds ADD COLUMN limit_device text NOT NULL DEFAULT '';
ALTER TABLE holds ADD COLUMN limit_version text NOT NULL DEFAULT '';

-- The tags whose devices take their turn first in a run of a job, in order.
ALTER TABLE jobs ADD COLUMN order_tags text[] NOT NULL DEFAULT '{}';

-- The virtual machines that ran on a device when it last reported, with the
-- addresses of their network cards, by which they are known as devices.
CREATE TABLE device_guests (
	device_id text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
	seq       bigint NOT NULL,
	name      text NOT NULL,
	macs      text[] NOT NULL,
	PRIMARY KEY (device_id, seq)
);

-- The runs a run waits for: a host's, for those of its guests.
ALTER TABLE runs ADD COLUMN after_runs text[] NOT NULL DEFAULT '{}';
