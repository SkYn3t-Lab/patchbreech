-- When the packages inside a running container were updated in place, and,
-- for a container that has been made again from the same image since, when
-- that had been: what was changed in it is gone.
ALTER TABLE device_containers ADD COLUMN patched_at timestamptz;
ALTER TABLE device_containers ADD COLUMN patch_lost_at timestamptz;
