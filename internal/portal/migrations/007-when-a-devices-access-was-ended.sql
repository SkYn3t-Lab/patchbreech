-- When a device's access was ended.
--
-- A rule on the Settings page removes a device some days after its access
-- was ended, and counts from this. A device whose access was ended before
-- this column was there has none: the portal gives it the day it first
-- looks, so that nothing is removed on the strength of a day nobody wrote
-- down.

ALTER TABLE devices ADD COLUMN ended timestamptz;
