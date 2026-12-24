-- A report can be mailed to its owner when it is made.
--
-- mail says its owner asked for that; base is the portal's own address as
-- its owner's browser knew it when the report was set up, which is what
-- the link in the mail leads to; mailed is when mail about it was last
-- handed to the mail server, and mail_problem why the last try was not.

ALTER TABLE reports ADD COLUMN mail boolean NOT NULL DEFAULT false;
ALTER TABLE reports ADD COLUMN base text NOT NULL DEFAULT '';
ALTER TABLE reports ADD COLUMN mailed timestamptz;
ALTER TABLE reports ADD COLUMN mail_problem text NOT NULL DEFAULT '';
