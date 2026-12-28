-- Webhooks: the addresses the portal calls when something happens.
--
-- The address is not here. It lets whoever has it post to the place it leads
-- to, so it is a secret, and only the name of the file that holds it is kept.
--
-- What waits to be sent is kept with the webhook, in its order, so that it is
-- sent after a restart too: a few calls at most, and usually none. Like the
-- rest of what the portal keeps about itself the rows are written whole
-- whenever one of them changes.
CREATE TABLE webhooks (
	seq       bigint PRIMARY KEY,
	id        text NOT NULL UNIQUE,
	name      text NOT NULL,
	file      text NOT NULL,
	form      text NOT NULL,
	events    text[] NOT NULL,
	off       boolean NOT NULL,
	base      text NOT NULL,
	made_by   text NOT NULL,
	made      timestamptz,
	waiting   jsonb NOT NULL,
	failed    bigint NOT NULL,
	next_try  timestamptz,
	last_call timestamptz,
	last_said text NOT NULL
);
