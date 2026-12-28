-- patchbreech - keeps a host's software up to date.
-- Copyright (C) 2026 SkYn3t Lab
-- SPDX-License-Identifier: LicenseRef-patchbreech
--
-- Everything the portal keeps, one row for each thing.
--
-- This file may change only until the first release whose portal keeps its
-- state in PostgreSQL. From that release on it is frozen, because databases
-- made with it exist: every change to the schema is then a new numbered file
-- beside this one.
--
-- A column that holds a moment is empty (NULL) where the portal holds none.
-- A table whose rows are a list in the portal's memory has the column seq,
-- the row's place in that list, and is keyed by its owner and seq, because a
-- list may hold the same value twice. No index is on a column whose length
-- the portal does not bound when the value arrives from another machine: an
-- index refuses a value of a few thousand bytes, and one refused row would
-- refuse a whole report.

-- The portal itself: one row.
CREATE TABLE portal (
	one        boolean PRIMARY KEY DEFAULT true CHECK (one),
	admin_hash text NOT NULL,
	seeded     boolean NOT NULL
);

-- Which portal is writing to this database: one portal writes to one
-- database. id names the portal while it runs and is empty when none does;
-- seen is when it last said so. Another portal may take the place once the
-- one named has not been heard from for a minute.
CREATE TABLE portal_writer (
	one  boolean PRIMARY KEY DEFAULT true CHECK (one),
	id   text NOT NULL,
	seen timestamptz NOT NULL
);

-- What was changed on the Settings page. A setting left at its default has
-- no row. A setting is a number or one of a few words.
CREATE TABLE settings (
	name   text PRIMARY KEY,
	number bigint,
	words  text,
	CHECK ((number IS NULL) <> (words IS NULL))
);

-- The default tags this portal has been given, so that one its owner
-- deleted stays deleted.
CREATE TABLE seeded_tags (
	seq  bigint PRIMARY KEY,
	name text NOT NULL
);

-- Tokens for adding a device that nobody has used yet, each as a hash.
CREATE TABLE enrol_tokens (
	seq     bigint PRIMARY KEY,
	hash    text NOT NULL,
	expires timestamptz
);

CREATE TABLE tags (
	name          text PRIMARY KEY,
	dynamic       boolean NOT NULL,
	rule_os       text NOT NULL,
	rule_arch     text NOT NULL,
	rule_name     text NOT NULL,
	rule_provider text NOT NULL,
	rule_security boolean NOT NULL,
	rule_pending  boolean NOT NULL,
	rule_reboot   boolean NOT NULL,
	rule_clean    boolean NOT NULL,
	rule_impact   text NOT NULL
);

-- A role an administrator made: a level in each area, kept whole. The three
-- built-in roles are part of the program and have no row. An account names
-- its role, and that is not a reference, because a built-in one has no row
-- to refer to.
CREATE TABLE roles (
	name   text PRIMARY KEY,
	about  text NOT NULL,
	grants jsonb NOT NULL
);

CREATE TABLE accounts (
	name              text PRIMARY KEY,
	role              text NOT NULL,
	email             text NOT NULL,
	salt              text NOT NULL,
	hash              text NOT NULL,
	rounds            bigint NOT NULL,
	disabled          boolean NOT NULL,
	second_factor     boolean NOT NULL,
	second_factor_key text NOT NULL,
	last_step         bigint NOT NULL,
	created           timestamptz,
	display           text NOT NULL,
	theme             text NOT NULL,
	palette           text NOT NULL,
	picture_set       timestamptz
);
-- A person signs in with their address, so it is theirs alone.
CREATE UNIQUE INDEX accounts_email ON accounts (email) WHERE email <> '';

CREATE TABLE api_keys (
	account   text NOT NULL REFERENCES accounts (name) ON DELETE CASCADE,
	seq       bigint NOT NULL,
	id        text NOT NULL,
	hash      text NOT NULL,
	label     text NOT NULL,
	about     text NOT NULL,
	created   timestamptz,
	last_used timestamptz,
	scope     jsonb NOT NULL,
	PRIMARY KEY (account, seq)
);
CREATE INDEX api_keys_id ON api_keys (id);

-- A signed-in browser, under the hash of its cookie. The account is empty
-- for a session opened with the administrator token.
CREATE TABLE sessions (
	hash    text PRIMARY KEY,
	csrf    text NOT NULL,
	expires timestamptz,
	account text REFERENCES accounts (name) ON DELETE CASCADE
);
CREATE INDEX sessions_account ON sessions (account);
CREATE INDEX sessions_expires ON sessions (expires);

CREATE TABLE pictures (
	account text PRIMARY KEY REFERENCES accounts (name) ON DELETE CASCADE,
	png     bytea NOT NULL
);

-- A device, and the plain facts of its latest report. reported says whether
-- it has reported at all. checks_catalogue is empty when the report carried
-- no results of security-setting checks, and inside_note when it carried no
-- reading of containers. scan_errors is jsonb: see the end of this file.
-- software_sum is a digest of the device's rows in device_software, by which
-- the portal knows a report whose software has not changed and leaves those
-- rows alone.
CREATE TABLE devices (
	id               text PRIMARY KEY,
	secret_hash      text NOT NULL,
	name             text NOT NULL,
	enrolled         timestamptz,
	last_seen        timestamptz,
	revoked          boolean NOT NULL,
	parent           text REFERENCES devices (id),
	manual_tags      text[] NOT NULL,
	can_root         boolean NOT NULL,
	can_scripts      boolean NOT NULL,
	can_reboot       boolean NOT NULL,
	last_poll        timestamptz,
	packages         bigint NOT NULL,
	reported         boolean NOT NULL,
	hostname         text NOT NULL,
	os               text NOT NULL,
	arch             text NOT NULL,
	agent            text NOT NULL,
	reboot_required  boolean NOT NULL,
	interval_seconds bigint NOT NULL,
	providers        text[] NOT NULL,
	scan_errors      jsonb,
	checks_catalogue text,
	inside_note      text,
	software_sum     text NOT NULL DEFAULT ''
);
CREATE INDEX devices_name ON devices (name);
CREATE INDEX devices_parent ON devices (parent);
CREATE INDEX devices_manual_tags ON devices USING gin (manual_tags);

-- What the latest report said is pending. first_seen is when this update,
-- at this version, was first reported by the device.
CREATE TABLE device_updates (
	device_id    text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
	seq          bigint NOT NULL,
	provider     text NOT NULL,
	name         text NOT NULL,
	installed    text NOT NULL,
	available    text NOT NULL,
	security_fix boolean NOT NULL,
	cves         text[] NOT NULL,
	severity     text NOT NULL,
	blocked      text NOT NULL,
	first_seen   timestamptz,
	PRIMARY KEY (device_id, seq)
);
CREATE INDEX device_updates_name ON device_updates (provider, name);
CREATE INDEX device_updates_security ON device_updates (device_id) WHERE security_fix;
-- Which devices wait for a fix of this vulnerability.
CREATE INDEX device_updates_cves ON device_updates USING gin (cves);

-- The machine as a thing that is owned.
CREATE TABLE device_assets (
	device_id      text PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
	maker          text NOT NULL,
	model          text NOT NULL,
	serial_number  text NOT NULL,
	firmware       text NOT NULL,
	hypervisor     text NOT NULL,
	system_name    text NOT NULL,
	system_id      text NOT NULL,
	system_version text NOT NULL,
	kernel         text NOT NULL,
	cpu            text NOT NULL,
	cores          bigint NOT NULL,
	memory_mb      bigint NOT NULL,
	booted         timestamptz
);
CREATE INDEX device_assets_system ON device_assets (system_id, system_version);
CREATE INDEX device_assets_serial ON device_assets (serial_number);

CREATE TABLE device_disks (
	device_id text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
	seq       bigint NOT NULL,
	name      text NOT NULL,
	gb        bigint NOT NULL,
	PRIMARY KEY (device_id, seq)
);

CREATE TABLE device_nets (
	device_id text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
	seq       bigint NOT NULL,
	name      text NOT NULL,
	mac       text NOT NULL,
	addresses text[] NOT NULL,
	PRIMARY KEY (device_id, seq)
);
CREATE INDEX device_nets_mac ON device_nets (mac);

-- Every piece of software the device last reported.
CREATE TABLE device_software (
	device_id text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
	seq       bigint NOT NULL,
	kind      text NOT NULL,
	name      text NOT NULL,
	version   text NOT NULL,
	PRIMARY KEY (device_id, seq)
);
CREATE INDEX device_software_name ON device_software (name, kind);

-- How each security setting was found to be.
CREATE TABLE device_checks (
	device_id text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
	seq       bigint NOT NULL,
	check_id  text NOT NULL,
	section   text NOT NULL,
	title     text NOT NULL,
	why       text NOT NULL,
	status    text NOT NULL,
	found     text NOT NULL,
	fix       text NOT NULL,
	reason    text NOT NULL,
	refs      text[] NOT NULL,
	PRIMARY KEY (device_id, seq)
);

-- The device's running containers, and what is installed inside each.
CREATE TABLE device_containers (
	device_id      text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
	seq            bigint NOT NULL,
	name           text NOT NULL,
	container_id   text NOT NULL,
	image          text NOT NULL,
	image_id       text NOT NULL,
	system_name    text NOT NULL,
	system_id      text NOT NULL,
	system_version text NOT NULL,
	state          text NOT NULL,
	note           text NOT NULL,
	read_at        timestamptz,
	left_out       bigint NOT NULL,
	PRIMARY KEY (device_id, seq)
);

CREATE TABLE device_container_packages (
	device_id text NOT NULL,
	container bigint NOT NULL,
	seq       bigint NOT NULL,
	kind      text NOT NULL,
	name      text NOT NULL,
	version   text NOT NULL,
	PRIMARY KEY (device_id, container, seq),
	FOREIGN KEY (device_id, container) REFERENCES device_containers (device_id, seq) ON DELETE CASCADE
);

CREATE TABLE scripts (
	id      text PRIMARY KEY,
	name    text NOT NULL,
	shell   text NOT NULL,
	body    text NOT NULL,
	updated timestamptz
);

-- A job, or a policy, which is a job that stands. The devices and tags it
-- names are not references: a job may name a tag that was deleted since,
-- and then that tag matches nothing.
CREATE TABLE jobs (
	id                  text PRIMARY KEY,
	title               text NOT NULL,
	description         text NOT NULL,
	devices             text[] NOT NULL,
	tags                text[] NOT NULL,
	tags_all            boolean NOT NULL,
	exclude_devices     text[] NOT NULL,
	exclude_tags        text[] NOT NULL,
	only_tags           text[] NOT NULL,
	actions_before      jsonb NOT NULL,
	actions_after       jsonb NOT NULL,
	choose_mode         text NOT NULL,
	choose_kinds        text[] NOT NULL,
	choose_match        text NOT NULL,
	choose_items        jsonb NOT NULL,
	choose_narrow       text NOT NULL,
	choose_exclude      text[] NOT NULL,
	choose_young        text[] NOT NULL,
	timing              text NOT NULL,
	run_at              timestamptz,
	cron                text NOT NULL,
	window_minutes      bigint NOT NULL,
	rollout             text NOT NULL,
	reboot              text NOT NULL,
	continue_on_failure boolean NOT NULL,
	retries             bigint NOT NULL,
	retry_delay         bigint NOT NULL,
	is_policy           boolean NOT NULL,
	min_age_days        bigint NOT NULL,
	approve             boolean NOT NULL,
	awaiting            timestamptz,
	enabled             boolean NOT NULL,
	created             timestamptz,
	last_run            timestamptz,
	times_run           bigint NOT NULL
);
CREATE INDEX jobs_created ON jobs (created);

-- A run is one job on one device, once. Its job may be deleted while the
-- run is kept, so job_id is not a reference. launch names the start of the
-- job that the run belongs to, and wave its turn in that start's roll-out.
CREATE TABLE runs (
	id                  text PRIMARY KEY,
	job_id              text NOT NULL,
	job_title           text NOT NULL,
	device_id           text NOT NULL REFERENCES devices (id),
	target              text NOT NULL,
	created             timestamptz,
	not_after           timestamptz,
	started             timestamptz,
	finished            timestamptz,
	state               text NOT NULL,
	launch              text NOT NULL,
	wave                bigint NOT NULL,
	window_seconds      bigint NOT NULL,
	continue_on_failure boolean NOT NULL,
	retries             bigint NOT NULL,
	retry_delay         bigint NOT NULL
);
CREATE INDEX runs_job ON runs (job_id, created);
CREATE INDEX runs_device ON runs (device_id, created);
CREATE INDEX runs_state ON runs (state);
CREATE INDEX runs_launch ON runs (launch);

-- The instructions of a run, as they are handed to the device's agent.
CREATE TABLE run_steps (
	run_id      text NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
	seq         bigint NOT NULL,
	kind        text NOT NULL,
	name        text NOT NULL,
	shell       text NOT NULL,
	body        text NOT NULL,
	choose      jsonb,
	if_required boolean NOT NULL,
	PRIMARY KEY (run_id, seq)
);

-- What the device said happened, step by step.
CREATE TABLE run_results (
	run_id      text NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
	seq         bigint NOT NULL,
	kind        text NOT NULL,
	name        text NOT NULL,
	status      text NOT NULL,
	exit_status bigint NOT NULL,
	output      text NOT NULL,
	PRIMARY KEY (run_id, seq)
);

-- What happened to each update a step installed.
CREATE TABLE run_result_items (
	run_id       text NOT NULL,
	result       bigint NOT NULL,
	seq          bigint NOT NULL,
	provider     text NOT NULL,
	name         text NOT NULL,
	from_version text NOT NULL,
	to_version   text NOT NULL,
	status       text NOT NULL,
	detail       text NOT NULL,
	PRIMARY KEY (run_id, result, seq),
	FOREIGN KEY (run_id, result) REFERENCES run_results (run_id, seq) ON DELETE CASCADE
);
CREATE INDEX run_result_items_name ON run_result_items (provider, name);

-- The activity record: who did what, and when.
CREATE TABLE events (
	id       bigserial PRIMARY KEY,
	happened timestamptz,
	who      text NOT NULL,
	what     text NOT NULL
);
CREATE INDEX events_happened ON events (happened);

-- Seven columns are jsonb, each a small thing that is written whole, read
-- whole and never searched by its parts:
--   api_keys.scope            everything a key is held to: its level in each
--                             area, its devices and its last day
--   roles.grants              a role's level in each area
--   devices.scan_errors       which kinds of update could not finish their
--                             scan and why, as the agent worded it
--   jobs.actions_before       the few actions of a job besides installing,
--   jobs.actions_after        in their order
--   jobs.choose_items         the updates picked by hand for a job
--   run_steps.choose          which updates a step installs, exactly as it
--                             is sent to the agent
