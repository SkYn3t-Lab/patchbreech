-- The numbers of each day.
--
-- The portal knew how things stand now and nothing of how they stood
-- before: how many devices were current last month, how long security
-- fixes waited, how much work was done in a week. This table keeps a
-- number for a day under a name, for the whole fleet (scope '') and, for
-- the few numbers that are asked by tag, for a tag (scope 'tag:' and its
-- name). Two kinds of number are kept: how things stood, written over
-- through the day so that what is left is how the day ended; and how much
-- happened, added to as it happens.
--
-- It is what the Dashboards page is drawn from, and it grows by a few
-- dozen rows a day for the fleet and three for each tag that is counted.
CREATE TABLE daily_numbers (
	day   date NOT NULL,
	scope text NOT NULL,
	name  text NOT NULL,
	value bigint NOT NULL,
	PRIMARY KEY (day, scope, name)
);
