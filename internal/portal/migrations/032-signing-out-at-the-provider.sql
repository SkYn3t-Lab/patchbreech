-- Signing out of the portal can also sign the person out at an OpenID
-- Connect provider. It is off for every provider there is, because it ends
-- the person's session for everything else they use there.
ALTER TABLE sso_providers ADD COLUMN sign_out boolean NOT NULL DEFAULT false;
