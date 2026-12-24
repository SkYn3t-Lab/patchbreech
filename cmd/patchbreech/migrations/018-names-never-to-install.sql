-- Names of updates that are never installed, whatever job, policy or button
-- asks: on every device, on the devices with one tag, or on one device.
--
-- An update that is held is marked in its device's list as one that cannot
-- be installed, with the reason, so nothing else has to know of holds. They
-- are the portal's own, like its settings, and are written whole whenever
-- one changes. A device is named by its ID and not referred to, because the
-- whole list is written before the devices are.
CREATE TABLE holds (
	seq     bigint PRIMARY KEY,
	id      text NOT NULL UNIQUE,
	pattern text NOT NULL,
	tag     text NOT NULL,
	device  text NOT NULL,
	why     text NOT NULL,
	made_by text NOT NULL,
	made    timestamptz
);
