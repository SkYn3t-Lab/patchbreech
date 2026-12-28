-- A report can be mailed with its spreadsheet attached, and only when its
-- owner asks for that.
ALTER TABLE reports ADD COLUMN attach boolean NOT NULL DEFAULT false;
-- Goals with a due date, such as no critical update pending by a day.
CREATE TABLE goals (
	seq     bigint PRIMARY KEY,
	id      text NOT NULL UNIQUE,
	name    text NOT NULL,
	what    text NOT NULL,
	tag     text NOT NULL,
	due     text NOT NULL,
	made_by text NOT NULL,
	made    timestamptz
);
