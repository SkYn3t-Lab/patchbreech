-- A program that no source knows.
--
-- no_source says of a program installed on Windows that winget matched it
-- to none of its sources, so that nothing can say whether a newer one
-- exists. The Not covered page lists these with what was put on a machine
-- by hand. It is false for everything a device reported before its agent
-- could tell, until that device reports again.

ALTER TABLE device_software ADD COLUMN no_source boolean NOT NULL DEFAULT false;
