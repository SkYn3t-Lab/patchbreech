-- Reports made on a schedule. A report is a list page's spreadsheet, as its
-- owner would be shown it, made every day, week or month and kept here.
-- The report itself is its owner's and goes when the account does.
--
-- What a report made is kept packed, the newest few for each report. It
-- hangs on the account and not on the report's row, because an account's
-- rows are written anew whenever anything of the account changes.

CREATE TABLE reports (
	account  text NOT NULL REFERENCES accounts (name) ON DELETE CASCADE,
	seq      bigint NOT NULL,
	id       text NOT NULL UNIQUE,
	name     text NOT NULL,
	page     text NOT NULL,
	query    text NOT NULL,
	every    text NOT NULL,
	weekday  bigint NOT NULL,
	monthday bigint NOT NULL,
	hour     bigint NOT NULL,
	keep     bigint NOT NULL,
	off      boolean NOT NULL,
	created  timestamptz,
	last_run timestamptz,
	problem  text NOT NULL,
	PRIMARY KEY (account, seq)
);

CREATE TABLE report_results (
	report  text NOT NULL,
	made    timestamptz NOT NULL,
	account text NOT NULL REFERENCES accounts (name) ON DELETE CASCADE,
	lines   bigint NOT NULL,
	size    bigint NOT NULL,
	gz      bytea NOT NULL,
	PRIMARY KEY (report, made)
);
