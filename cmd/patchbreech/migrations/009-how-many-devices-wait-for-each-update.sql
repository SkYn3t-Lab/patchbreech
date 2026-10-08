-- How many devices wait for each update.
--
-- device_updates has a row for every update pending on every device, which
-- is what a device's own page needs. The pages about the whole fleet read
-- every one of those rows out of the portal's memory, which is why the
-- portal held them all: three hundred for each of a thousand devices is
-- most of what a portal weighs. This table holds one row for each update
-- that can be installed somewhere, at the version it would bring, with how
-- many devices wait for it, and that is what the pages about the fleet
-- read. The devices themselves are found by the update's name when a page
-- shows them.
--
-- An update counts here as it does on the Patches page: it names the
-- version it brings and nothing holds it back. A device whose access was
-- ended is not counted, and is counted again should its access ever be
-- given back.
--
-- What is said of an update beside its count, whether it is a security
-- fix, what it fixes, how its publisher rates it and a version it would
-- replace, is taken from the first row that brings it here and is that of
-- one device: the same update is the same thing on every device, except
-- for the version it replaces, which is an example and is called one.
--
-- The database keeps the counts right by itself, in triggers, so that
-- nothing that writes device_updates can forget to: a report, a restore
-- from a backup, a data directory read in from an earlier version.

-- What an update's publisher records about restarting, which Windows
-- Update is the one to state, is part of what installing the update takes.
-- It was not kept, so after the portal was started again it was not known
-- until the device next reported. A list that is already here gains it
-- when its device next reports a change.
ALTER TABLE device_updates ADD COLUMN restart text NOT NULL DEFAULT '';

CREATE TABLE pending_updates (
	provider     text NOT NULL,
	name         text NOT NULL,
	available    text NOT NULL,
	installed    text NOT NULL,
	security_fix boolean NOT NULL,
	cves         text[] NOT NULL,
	severity     text NOT NULL,
	restart      text NOT NULL,
	devices      bigint NOT NULL,
	PRIMARY KEY (provider, name, available)
);

INSERT INTO pending_updates (provider, name, available, installed, security_fix, cves, severity, restart, devices)
SELECT f.provider, f.name, f.available, f.installed, f.security_fix, f.cves, f.severity, f.restart, g.n
FROM (SELECT DISTINCT ON (u.provider, u.name, u.available) u.*
	FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
	WHERE u.available <> '' AND u.blocked = ''
	ORDER BY u.provider, u.name, u.available, u.device_id, u.seq) f
JOIN (SELECT u.provider, u.name, u.available, count(*) AS n
	FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
	WHERE u.available <> '' AND u.blocked = ''
	GROUP BY u.provider, u.name, u.available) g
USING (provider, name, available);

-- The devices that wait for an update are found by its name and the
-- version it brings, a few at a time in the order of their IDs, which this
-- index gives without sorting.
CREATE INDEX device_updates_waiting ON device_updates (provider, name, available, device_id) WHERE available <> '' AND blocked = '';

-- Rows added to device_updates: each update is counted once more for each
-- row of a device that is not ended.
CREATE FUNCTION updates_added() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	INSERT INTO pending_updates AS p (provider, name, available, installed, security_fix, cves, severity, restart, devices)
	SELECT f.provider, f.name, f.available, f.installed, f.security_fix, f.cves, f.severity, f.restart, g.n
	FROM (SELECT DISTINCT ON (a.provider, a.name, a.available) a.*
		FROM added a JOIN devices d ON d.id = a.device_id AND NOT d.revoked
		WHERE a.available <> '' AND a.blocked = ''
		ORDER BY a.provider, a.name, a.available, a.device_id, a.seq) f
	JOIN (SELECT a.provider, a.name, a.available, count(*) AS n
		FROM added a JOIN devices d ON d.id = a.device_id AND NOT d.revoked
		WHERE a.available <> '' AND a.blocked = ''
		GROUP BY a.provider, a.name, a.available) g
	USING (provider, name, available)
	ON CONFLICT (provider, name, available) DO UPDATE SET devices = p.devices + EXCLUDED.devices;
	RETURN NULL;
END $$;
CREATE TRIGGER updates_added AFTER INSERT ON device_updates
	REFERENCING NEW TABLE AS added FOR EACH STATEMENT EXECUTE FUNCTION updates_added();

-- Rows taken from device_updates: each update is counted once less for
-- each row of a device that is not ended, and an update no device waits
-- for any more is no longer listed.
CREATE FUNCTION updates_removed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	UPDATE pending_updates p SET devices = p.devices - g.n
	FROM (SELECT r.provider, r.name, r.available, count(*) AS n
		FROM removed r JOIN devices d ON d.id = r.device_id AND NOT d.revoked
		WHERE r.available <> '' AND r.blocked = ''
		GROUP BY r.provider, r.name, r.available) g
	WHERE p.provider = g.provider AND p.name = g.name AND p.available = g.available;
	DELETE FROM pending_updates p USING removed r
	WHERE p.provider = r.provider AND p.name = r.name AND p.available = r.available AND p.devices <= 0;
	RETURN NULL;
END $$;
CREATE TRIGGER updates_removed AFTER DELETE ON device_updates
	REFERENCING OLD TABLE AS removed FOR EACH STATEMENT EXECUTE FUNCTION updates_removed();

-- A row that is changed where it stands is taken out of the count as it
-- was and put into it as it is.
CREATE FUNCTION updates_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	UPDATE pending_updates p SET devices = p.devices - g.n
	FROM (SELECT r.provider, r.name, r.available, count(*) AS n
		FROM removed r JOIN devices d ON d.id = r.device_id AND NOT d.revoked
		WHERE r.available <> '' AND r.blocked = ''
		GROUP BY r.provider, r.name, r.available) g
	WHERE p.provider = g.provider AND p.name = g.name AND p.available = g.available;
	INSERT INTO pending_updates AS p (provider, name, available, installed, security_fix, cves, severity, restart, devices)
	SELECT f.provider, f.name, f.available, f.installed, f.security_fix, f.cves, f.severity, f.restart, g.n
	FROM (SELECT DISTINCT ON (a.provider, a.name, a.available) a.*
		FROM added a JOIN devices d ON d.id = a.device_id AND NOT d.revoked
		WHERE a.available <> '' AND a.blocked = ''
		ORDER BY a.provider, a.name, a.available, a.device_id, a.seq) f
	JOIN (SELECT a.provider, a.name, a.available, count(*) AS n
		FROM added a JOIN devices d ON d.id = a.device_id AND NOT d.revoked
		WHERE a.available <> '' AND a.blocked = ''
		GROUP BY a.provider, a.name, a.available) g
	USING (provider, name, available)
	ON CONFLICT (provider, name, available) DO UPDATE SET devices = p.devices + EXCLUDED.devices;
	DELETE FROM pending_updates p USING removed r
	WHERE p.provider = r.provider AND p.name = r.name AND p.available = r.available AND p.devices <= 0;
	RETURN NULL;
END $$;
CREATE TRIGGER updates_changed AFTER UPDATE ON device_updates
	REFERENCING OLD TABLE AS removed NEW TABLE AS added FOR EACH STATEMENT EXECUTE FUNCTION updates_changed();

-- A device whose access is ended stops being counted, and one whose access
-- is given back is counted again.
CREATE FUNCTION updates_of_ended() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	IF NEW.revoked AND NOT OLD.revoked THEN
		UPDATE pending_updates p SET devices = p.devices - g.n
		FROM (SELECT u.provider, u.name, u.available, count(*) AS n
			FROM device_updates u
			WHERE u.device_id = NEW.id AND u.available <> '' AND u.blocked = ''
			GROUP BY u.provider, u.name, u.available) g
		WHERE p.provider = g.provider AND p.name = g.name AND p.available = g.available;
		DELETE FROM pending_updates p USING device_updates u
		WHERE u.device_id = NEW.id AND p.provider = u.provider AND p.name = u.name AND p.available = u.available AND p.devices <= 0;
	ELSIF OLD.revoked AND NOT NEW.revoked THEN
		INSERT INTO pending_updates AS p (provider, name, available, installed, security_fix, cves, severity, restart, devices)
		SELECT f.provider, f.name, f.available, f.installed, f.security_fix, f.cves, f.severity, f.restart, g.n
		FROM (SELECT DISTINCT ON (u.provider, u.name, u.available) u.*
			FROM device_updates u
			WHERE u.device_id = NEW.id AND u.available <> '' AND u.blocked = ''
			ORDER BY u.provider, u.name, u.available, u.seq) f
		JOIN (SELECT u.provider, u.name, u.available, count(*) AS n
			FROM device_updates u
			WHERE u.device_id = NEW.id AND u.available <> '' AND u.blocked = ''
			GROUP BY u.provider, u.name, u.available) g
		USING (provider, name, available)
		ON CONFLICT (provider, name, available) DO UPDATE SET devices = p.devices + EXCLUDED.devices;
	END IF;
	RETURN NULL;
END $$;
CREATE TRIGGER updates_of_ended AFTER UPDATE OF revoked ON devices
	FOR EACH ROW EXECUTE FUNCTION updates_of_ended();

-- A device that is removed takes its pending updates with it first, while
-- it can still be seen whether the device was counted.
CREATE FUNCTION updates_of_removed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	DELETE FROM device_updates WHERE device_id = OLD.id;
	RETURN OLD;
END $$;
CREATE TRIGGER updates_of_removed BEFORE DELETE ON devices
	FOR EACH ROW EXECUTE FUNCTION updates_of_removed();
