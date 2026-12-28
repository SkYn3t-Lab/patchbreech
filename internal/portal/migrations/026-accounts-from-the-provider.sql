-- Accounts made by the identity provider (SCIM 2.0).
--
-- A provider that is let make accounts, with the hash of the token it shows
-- and what the accounts it makes may be. Apart from sso_providers, because
-- those rows are shown to whoever may read the settings and a hash is not.
CREATE TABLE sso_provisioning (
	seq       bigint PRIMARY KEY,
	provider  text NOT NULL UNIQUE,
	hash      text NOT NULL,
	role      text NOT NULL,
	most      text NOT NULL,
	says_role boolean NOT NULL,
	made_by   text NOT NULL,
	made      timestamptz
);

-- What a provider keeps of an account: at most one provider for an account.
CREATE TABLE account_given (
	account   text PRIMARY KEY REFERENCES accounts (name) ON DELETE CASCADE,
	provider  text NOT NULL,
	id        text NOT NULL,
	external  text NOT NULL,
	user_name text NOT NULL,
	changed   timestamptz,
	UNIQUE (provider, id)
);
