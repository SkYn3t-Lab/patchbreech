-- The views a person saved: a page of the portal as they narrowed it, under
-- a name of their choosing, to open again with one press. A view is its
-- owner's, and goes when the account does. One that is shared is offered
-- to everybody on the page it is a view of.

CREATE TABLE saved_views (
	account text NOT NULL REFERENCES accounts (name) ON DELETE CASCADE,
	seq     bigint NOT NULL,
	name    text NOT NULL,
	page    text NOT NULL,
	query   text NOT NULL,
	shared  boolean NOT NULL,
	PRIMARY KEY (account, seq)
);
