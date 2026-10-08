-- How many devices have each version of each piece of software.
--
-- device_software has a row for every package on every device, which is
-- what a device's own page needs and far too much to read for a page about
-- the whole fleet: at two thousand devices the Software page read three
-- million rows for every request. This table holds one row for each
-- version of each package that any device has, with how many devices have
-- it, and that is what the pages about the fleet read.
--
-- The database keeps it right by itself, in triggers, so that nothing that
-- writes device_software can forget to: a report, a restore from a backup,
-- a data directory read in from an earlier version. A device whose access
-- was ended is not counted, as the Software page never counted it, and is
-- counted again should its access ever be given back.
--
-- It counts each version once for a device. So a device's list holds each
-- version of a package once, which the portal sees to before it writes a
-- list, and which this step puts right in the lists already here.

DELETE FROM device_software a USING device_software b
WHERE a.device_id = b.device_id AND a.kind = b.kind AND a.name = b.name AND a.version = b.version AND a.seq > b.seq;

CREATE TABLE software_versions (
	kind    text NOT NULL,
	name    text NOT NULL,
	version text NOT NULL,
	devices bigint NOT NULL,
	PRIMARY KEY (kind, name, version)
);

INSERT INTO software_versions (kind, name, version, devices)
SELECT s.kind, s.name, s.version, count(*)
FROM device_software s JOIN devices d ON d.id = s.device_id AND NOT d.revoked
GROUP BY s.kind, s.name, s.version;

-- The devices that have a package are found by its name, a few at a time
-- in the order of their IDs, which this index gives without sorting.
CREATE INDEX device_software_named ON device_software (name, kind, device_id);
DROP INDEX device_software_name;

-- Rows added to device_software: each version is counted once more for
-- each device that is not ended.
CREATE FUNCTION software_added() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	INSERT INTO software_versions AS v (kind, name, version, devices)
	SELECT a.kind, a.name, a.version, count(*)
	FROM added a JOIN devices d ON d.id = a.device_id AND NOT d.revoked
	GROUP BY a.kind, a.name, a.version
	ON CONFLICT (kind, name, version) DO UPDATE SET devices = v.devices + EXCLUDED.devices;
	RETURN NULL;
END $$;
CREATE TRIGGER software_added AFTER INSERT ON device_software
	REFERENCING NEW TABLE AS added FOR EACH STATEMENT EXECUTE FUNCTION software_added();

-- Rows taken from device_software: each version is counted once less for
-- each device that is not ended, and a version no device has any more is
-- no longer listed.
CREATE FUNCTION software_removed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	UPDATE software_versions v SET devices = v.devices - g.n
	FROM (SELECT r.kind, r.name, r.version, count(*) AS n
		FROM removed r JOIN devices d ON d.id = r.device_id AND NOT d.revoked
		GROUP BY r.kind, r.name, r.version) g
	WHERE v.kind = g.kind AND v.name = g.name AND v.version = g.version;
	DELETE FROM software_versions v USING removed r
	WHERE v.kind = r.kind AND v.name = r.name AND v.version = r.version AND v.devices <= 0;
	RETURN NULL;
END $$;
CREATE TRIGGER software_removed AFTER DELETE ON device_software
	REFERENCING OLD TABLE AS removed FOR EACH STATEMENT EXECUTE FUNCTION software_removed();

-- A device whose access is ended stops being counted, and one whose access
-- is given back is counted again.
CREATE FUNCTION software_of_ended() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	IF NEW.revoked AND NOT OLD.revoked THEN
		UPDATE software_versions v SET devices = v.devices - 1
		FROM device_software s
		WHERE s.device_id = NEW.id AND v.kind = s.kind AND v.name = s.name AND v.version = s.version;
		DELETE FROM software_versions v USING device_software s
		WHERE s.device_id = NEW.id AND v.kind = s.kind AND v.name = s.name AND v.version = s.version AND v.devices <= 0;
	ELSIF OLD.revoked AND NOT NEW.revoked THEN
		INSERT INTO software_versions AS v (kind, name, version, devices)
		SELECT s.kind, s.name, s.version, 1 FROM device_software s WHERE s.device_id = NEW.id
		ON CONFLICT (kind, name, version) DO UPDATE SET devices = v.devices + 1;
	END IF;
	RETURN NULL;
END $$;
CREATE TRIGGER software_of_ended AFTER UPDATE OF revoked ON devices
	FOR EACH ROW EXECUTE FUNCTION software_of_ended();

-- A device that is removed takes its software with it first, while it can
-- still be seen whether the device was counted.
CREATE FUNCTION software_of_removed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	DELETE FROM device_software WHERE device_id = OLD.id;
	RETURN OLD;
END $$;
CREATE TRIGGER software_of_removed BEFORE DELETE ON devices
	FOR EACH ROW EXECUTE FUNCTION software_of_removed();
