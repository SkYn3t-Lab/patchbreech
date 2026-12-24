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
