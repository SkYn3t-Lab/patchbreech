-- Since when something needs a person's attention, and who is told of it.
--
-- unchecked_since is since when a device's scans could not check some kind
-- of update, and nothing while they check every kind. A policy's trouble is
-- why it is not doing its work (it covers no device, a run was not approved
-- in time, no device took its last run) and trouble_since since when. An
-- account with alerts asked to be told by mail when updating stops
-- somewhere: alerts_base is the portal's own address as that person's
-- browser knew it, which the links in the mail lead to, alerts_told is
-- until when they have been told, and alerts_problem why the last mail
-- could not be sent.

ALTER TABLE devices ADD COLUMN unchecked_since timestamptz;
ALTER TABLE jobs ADD COLUMN trouble text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN trouble_since timestamptz;
ALTER TABLE accounts ADD COLUMN alerts boolean NOT NULL DEFAULT false;
ALTER TABLE accounts ADD COLUMN alerts_base text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN alerts_told timestamptz;
ALTER TABLE accounts ADD COLUMN alerts_problem text NOT NULL DEFAULT '';
