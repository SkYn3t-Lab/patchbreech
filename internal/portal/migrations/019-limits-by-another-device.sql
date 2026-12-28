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

-- Checks tied to a package: a saved script that says whether something still
-- holds, run where the package has become another version, and one that
-- repairs it. The scripts are named by their IDs and not referred to, because
-- the whole list is written before the scripts are.
CREATE TABLE package_checks (
	seq     bigint PRIMARY KEY,
	id      text NOT NULL UNIQUE,
	name    text NOT NULL,
	package text NOT NULL,
	tag     text NOT NULL,
	device  text NOT NULL,
	script  text NOT NULL,
	repair  text NOT NULL,
	made_by text NOT NULL,
	made    timestamptz
);

-- How each stands on a device: for which version of the package, since when,
-- and what the script said.
CREATE TABLE device_package_checks (
	device_id text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
	check_id  text NOT NULL,
	name      text NOT NULL,
	found     text NOT NULL,
	state     text NOT NULL,
	since     timestamptz,
	output    text NOT NULL,
	run_id    text NOT NULL,
	PRIMARY KEY (device_id, check_id)
);
ALTER TABLE runs ADD COLUMN check_id text NOT NULL DEFAULT '';
ALTER TABLE run_steps ADD COLUMN repair_shell text NOT NULL DEFAULT '';
ALTER TABLE run_steps ADD COLUMN repair text NOT NULL DEFAULT '';

-- What is out of date inside a container's image: when that was asked, why
-- it is not known, and each package with the version its system has now.
ALTER TABLE device_containers ADD COLUMN late_at timestamptz;
ALTER TABLE device_containers ADD COLUMN late_note text NOT NULL DEFAULT '';
CREATE TABLE device_container_updates (
	device_id    text NOT NULL,
	container    bigint NOT NULL,
	seq          bigint NOT NULL,
	kind         text NOT NULL,
	name         text NOT NULL,
	installed    text NOT NULL,
	available    text NOT NULL,
	security_fix boolean NOT NULL,
	cves         text[] NOT NULL,
	severity     text NOT NULL,
	PRIMARY KEY (device_id, container, seq),
	FOREIGN KEY (device_id, container) REFERENCES device_containers (device_id, seq) ON DELETE CASCADE
);

-- The programs that are updated from the file on their maker's release page:
-- where each is, where it comes from, how it is checked and proved, as the
-- agent is told it, and which devices it is for.
CREATE TABLE vendor_programs (
	seq        bigint PRIMARY KEY,
	id         text NOT NULL UNIQUE,
	name       text NOT NULL,
	tag        text NOT NULL,
	device     text NOT NULL,
	definition jsonb NOT NULL,
	made_by    text NOT NULL,
	made       timestamptz
);
