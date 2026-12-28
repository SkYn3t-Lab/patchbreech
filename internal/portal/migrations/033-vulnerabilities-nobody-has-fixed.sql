-- The vulnerabilities nobody has published a fix for. They are never written
-- for a device: a device's are what its installed software joins to.

-- The source package of each installed package that goes by another name
-- than its source, as the device itself reported it, and null otherwise.
ALTER TABLE device_software ADD COLUMN source text;
-- For the devices that have a source package (openDevices).
CREATE INDEX device_software_source ON device_software ((coalesce(nullif(source, ''), name))) WHERE kind = 'apt';

-- What Debian's and Ubuntu's data call open in each source package of a
-- release, in their own words.
CREATE TABLE open_vulns (
	release text NOT NULL,
	source  text NOT NULL,
	cve     text NOT NULL,
	status  text NOT NULL,
	urgency text NOT NULL,
	rank    bigint NOT NULL,
	PRIMARY KEY (release, source, cve)
);
CREATE INDEX open_vulns_cve ON open_vulns (cve);

-- When each release's data was last read.
CREATE TABLE open_vuln_releases (
	release text PRIMARY KEY,
	fetched timestamptz NOT NULL
);

-- A line for each open vulnerability that some device has, counted by the
-- portal now and then: counting it from every device's software takes
-- seconds with ten thousand devices, and a page may not wait for that.
CREATE TABLE open_vuln_counts (
	cve      text PRIMARY KEY,
	rank     bigint NOT NULL,
	devices  bigint NOT NULL,
	packages text NOT NULL,
	says     text NOT NULL
);
