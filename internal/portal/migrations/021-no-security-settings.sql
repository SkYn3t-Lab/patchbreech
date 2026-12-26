-- A device's record holds nothing about the machine's security settings:
-- the table of results and the name of the set of checks go, and so does
-- every saved view and report of the page that showed them.
DROP TABLE device_checks;
ALTER TABLE devices DROP COLUMN checks_catalog;
DELETE FROM report_results WHERE report IN (SELECT id FROM reports WHERE page = '/security-settings');
DELETE FROM reports WHERE page = '/security-settings';
DELETE FROM saved_views WHERE page = '/security-settings';
