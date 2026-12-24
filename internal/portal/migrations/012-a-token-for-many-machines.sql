-- A token that enrolls many machines, and the last names spelled the
-- earlier way.
--
-- A token enrolled one machine and was spent. To put agents on a whole
-- site with one command, the same token has to be good for many: it is
-- given a number of machines it may enroll and counts the ones it has, it
-- carries the tags each machine it enrolls is given, and it has a label
-- and the name of whoever made it, so that the page that lists the tokens
-- still in force can say which is which and one can be withdrawn.
--
-- A token that is already here is good for one machine, as it always was.
--
-- The table and one column were named with the British spelling the
-- program had until 0.55.0. They take the American one here, with the
-- setting that says how long a token lasts.
ALTER TABLE enrol_tokens RENAME TO enroll_tokens;
ALTER TABLE enroll_tokens ADD COLUMN uses integer NOT NULL DEFAULT 1;
ALTER TABLE enroll_tokens ADD COLUMN used integer NOT NULL DEFAULT 0;
ALTER TABLE enroll_tokens ADD COLUMN tags text[] NOT NULL DEFAULT '{}';
ALTER TABLE enroll_tokens ADD COLUMN label text NOT NULL DEFAULT '';
ALTER TABLE enroll_tokens ADD COLUMN made_by text NOT NULL DEFAULT '';
ALTER TABLE devices RENAME COLUMN checks_catalogue TO checks_catalog;
UPDATE settings SET name = 'enroll_hours' WHERE name = 'enrol_hours';
