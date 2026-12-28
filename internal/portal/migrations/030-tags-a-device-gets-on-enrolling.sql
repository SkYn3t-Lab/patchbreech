-- The names of devices, from a list, that get a tag when they enroll.
ALTER TABLE tags ADD COLUMN expected text[] NOT NULL DEFAULT '{}';
