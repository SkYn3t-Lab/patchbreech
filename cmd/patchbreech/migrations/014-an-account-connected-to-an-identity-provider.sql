-- An account connected to an identity provider, for single sign-on.
--
-- A person may sign in to the portal by signing in to their organization's
-- identity provider. The account they are signed in to is the one that
-- carries the provider's address and the provider's own, lasting identifier
-- for that person, which they put there by connecting the account once.
--
-- An account that is already here is connected to nothing, which is what
-- the two empty values say.
ALTER TABLE accounts ADD COLUMN sso_issuer text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN sso_subject text NOT NULL DEFAULT '';
