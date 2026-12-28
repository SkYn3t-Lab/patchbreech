-- A sign-in provider can be let make an account at a person's first
-- sign-in, with a role taken from the provider's groups by a table. All of
-- it is off for every provider there is.
ALTER TABLE sso_providers ADD COLUMN create_accounts boolean NOT NULL DEFAULT false;
ALTER TABLE sso_providers ADD COLUMN groups_claim text NOT NULL DEFAULT '';
ALTER TABLE sso_providers ADD COLUMN group_roles text NOT NULL DEFAULT '';
ALTER TABLE sso_providers ADD COLUMN group_admins boolean NOT NULL DEFAULT false;
-- An account made that way keeps following the groups.
ALTER TABLE account_sso ADD COLUMN made boolean NOT NULL DEFAULT false;
