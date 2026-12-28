-- How many versions each package has, and how many installs of it.
--
-- software_versions has a row for each version of each package. In a fleet
-- where every device has a version of its own, that is a row for each
-- device again, and a page that lists packages by name read all of them
-- to put a few hundred names on a page. This table holds one row for a
-- name, which is what that page reads.
--
-- It is kept right by a trigger on software_versions, which is itself kept
-- right by triggers on device_software: nothing that writes a device's
-- software can leave either behind. installs is every install of the
-- package, so a device with two versions of it is counted twice, as the
-- Software page has always counted.

CREATE TABLE software_names (
	kind     text NOT NULL,
	name     text NOT NULL,
	versions bigint NOT NULL,
	installs bigint NOT NULL,
	PRIMARY KEY (kind, name)
);

INSERT INTO software_names (kind, name, versions, installs)
SELECT kind, name, count(*), sum(devices) FROM software_versions GROUP BY kind, name;

-- The page lists names in this order, which the index gives a page of
-- without sorting the rest.
CREATE INDEX software_names_order ON software_names (lower(name) COLLATE "C", kind COLLATE "C");

CREATE FUNCTION software_version_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	IF TG_OP = 'INSERT' THEN
		INSERT INTO software_names AS n (kind, name, versions, installs) VALUES (NEW.kind, NEW.name, 1, NEW.devices)
		ON CONFLICT (kind, name) DO UPDATE SET versions = n.versions + 1, installs = n.installs + EXCLUDED.installs;
	ELSIF TG_OP = 'UPDATE' THEN
		UPDATE software_names SET installs = installs + NEW.devices - OLD.devices WHERE kind = NEW.kind AND name = NEW.name;
	ELSE
		UPDATE software_names SET versions = versions - 1, installs = installs - OLD.devices WHERE kind = OLD.kind AND name = OLD.name;
		DELETE FROM software_names WHERE kind = OLD.kind AND name = OLD.name AND versions <= 0;
	END IF;
	RETURN NULL;
END $$;
CREATE TRIGGER software_version_changed AFTER INSERT OR UPDATE OF devices OR DELETE ON software_versions
	FOR EACH ROW EXECUTE FUNCTION software_version_changed();
