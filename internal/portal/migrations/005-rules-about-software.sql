-- The rules an administrator makes about software: a package that must not
-- be installed, must be installed, or must be at least a version, on every
-- device or on the devices with one tag. They are the portal's own, like
-- its settings, and are written whole whenever one changes.

CREATE TABLE software_rules (
	seq     bigint PRIMARY KEY,
	id      text NOT NULL UNIQUE,
	name    text NOT NULL,
	kind    text NOT NULL,
	pattern text NOT NULL,
	must    text NOT NULL,
	version text NOT NULL,
	tag     text NOT NULL
);
