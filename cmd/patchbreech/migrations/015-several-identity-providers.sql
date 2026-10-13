-- Several identity providers, each of its own kind.
--
-- A portal may let people sign in through more than one identity provider,
-- by OpenID Connect or by SAML 2.0. Each provider is a row: a short ID that
-- never changes, because it is in the address the provider sends a browser
-- back to; the name on its button; its kind; and what its kind needs. A
-- provider's secret is never here: the row names a file in the folder of
-- secrets the portal is started with.
--
-- They are the portal's own, like its settings, and are written whole
-- whenever one changes.
CREATE TABLE sso_providers (
	seq      bigint PRIMARY KEY,
	id       text NOT NULL UNIQUE,
	name     text NOT NULL,
	kind     text NOT NULL,
	off      boolean NOT NULL,
	issuer   text NOT NULL,
	client   text NOT NULL,
	secret   text NOT NULL,
	metadata text NOT NULL
);

-- An account is connected to a provider by the provider's own, lasting
-- identifier for its owner, and may be connected to several.
CREATE TABLE account_sso (
	account  text NOT NULL REFERENCES accounts (name) ON DELETE CASCADE,
	seq      bigint NOT NULL,
	provider text NOT NULL,
	issuer   text NOT NULL,
	subject  text NOT NULL,
	PRIMARY KEY (account, seq)
);

-- The one provider the version before kept in three settings becomes the
-- first row, with the ID "sso", and its secret is looked for under the
-- name "sso" in the folder of secrets.
INSERT INTO sso_providers (seq, id, name, kind, off, issuer, client, secret, metadata)
SELECT 0, 'sso',
	COALESCE((SELECT words FROM settings WHERE name = 'sso_name'), 'single sign-on'),
	'oidc', false,
	COALESCE((SELECT words FROM settings WHERE name = 'sso_issuer'), ''),
	COALESCE((SELECT words FROM settings WHERE name = 'sso_client'), ''),
	'sso', ''
WHERE EXISTS (SELECT 1 FROM settings WHERE name IN ('sso_issuer', 'sso_client'));

INSERT INTO account_sso (account, seq, provider, issuer, subject)
SELECT name, 0, 'sso', sso_issuer, sso_subject FROM accounts WHERE sso_subject <> '';

DELETE FROM settings WHERE name IN ('sso_issuer', 'sso_client', 'sso_name');
ALTER TABLE accounts DROP COLUMN sso_issuer;
ALTER TABLE accounts DROP COLUMN sso_subject;
