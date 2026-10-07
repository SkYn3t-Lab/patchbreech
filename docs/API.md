# The API

What the portal's pages show and do, as JSON, for other programs:
dashboards, monitoring, scripts, a ticket system.

It lives under `/api/v2`. (`/api/v1` is the agents' own protocol and not
for anything else.) The portal describes it to whoever asks:

```sh
curl -s -H "Authorization: Bearer $KEY" https://portal.example/api/v2
```

## Keys

A program signs in with a key. (Other products call this a personal access
token.) A person makes one on their own account page, under **API keys**,
saying what it is for, what it may do, where, and until when. The key is
shown once; the portal keeps only a hash of it.

**A key acts as the person who made it**: under their name in the activity
record, and never with more than their role allows. There is nothing a key
can do that its owner could not do on a page.

| The owner's role | A key of theirs may at most |
|---|---|
| viewer | read everything below |
| operator, admin | also send work to devices and make and run jobs |

Accounts, settings, scripts and deleting anything are not in the API: those
are done on a page, by a person.

Send the key with every request:

```
Authorization: Bearer pb_0123456789ab_...
```

A key stops working when it is revoked on the account page, when its last
day has passed, when its account is turned off, and when its account is
deleted. The account page shows for each key what it may do, where, until
when, and when it was last used. An account has at most ten.

## Scopes

A key is made for no more than the program needs. Three things are chosen
when it is made, and cannot be changed afterwards: make another key.

**What it may do.** Every key reads. Besides that, any of:

| Needs | The key may |
|---|---|
| `check` | have a device check for updates |
| `install` | install updates |
| `restart` | restart devices |
| `jobs` | make, change and run jobs and policies, and approve or skip a policy's run |

Each is its own. A key with `install` and not `restart` is refused an
install that asks for a restart afterwards. A key with `jobs` may make or
run a job only if it may also do what the job does: `install` for a job
that installs, `restart` for one that may restart, `check` for one that
only refreshes the package lists. Turning a job off, and skipping a
policy's run, need `jobs` alone.

A key never does more than its owner's role allows **at the moment of each
request**. If the owner is made a viewer, every key of theirs reads only
from then on, whatever it was made for, and does again what it was made for
if the role is given back.

**Where.** Every device, or only the devices that carry one of some chosen
tags. A key for some devices only is told nothing of the others:

- `devices`, `software`, `patches`, `overview` and `tags` leave them out
  and count only its own;
- asking for another device by its ID answers 404, exactly as for an ID
  that does not exist;
- it sees a job or a policy only if every device that job would touch is
  one of its own, and a job's runs on other devices are left out;
- it may make or run a job only if every device the job would touch is one
  of its own; a job it makes is held to its tags for as long as the job
  exists, whoever runs it later;
- it may not read the activity record, which is about every device.

Which devices are a key's own is looked up at each request: a device that
gains one of its tags is its own from then on, and one that loses them is
gone for it.

**Until when.** No end, or a last day. The day after, the key answers 403
to everything, and the account page marks it as ended.

A key made before keys had a scope keeps working as it always did:
everything its owner may do, on every device, with no end. The account
page says so for each such key.

`GET /api/v2` tells a key what it is: `key.may` lists what it may do right
now, `key.only_devices_tagged` its tags (empty for every device) and
`key.until` its last day or `null`.

A refusal is always a 403 with one sentence saying what the key lacks:

```json
{"error": "this key may not install updates"}
{"error": "this key ended on 2026-11-01"}
{"error": "this key's account has the role viewer, and this needs the role operator"}
{"error": "this key is for devices tagged web only, and this job would reach others"}
```

## Answers

Every answer is JSON. A failure is `{"error": "what went wrong"}` with a
status that says what kind:

| Status | Meaning |
|---|---|
| 200, 201 | done; 201 when something was made |
| 400 | the request is not acceptable, and the error says why |
| 401 | no key, or one that does not work |
| 403 | the key may not do this, or has ended: the error says which |
| 404 | there is nothing with that ID, nothing the key may know of, or no such part of the API |
| 429 | too many failed attempts from anywhere in the last minute |

Times are RFC 3339. A time that has not happened yet is `null`.

## Reading

Every key may read. "Own devices" marks what a key for some devices only
gets less of.

| Request | Needs | Answers with |
|---|---|---|
| `GET /api/v2` | read | The version, who the key is, and every path below. |
| `GET /api/v2/overview` | read | The counts on the Overview page: devices, up to date, with updates or security fixes pending, needing a restart, not reporting; pending by kind and by what installing takes; runs in the last seven days. Own devices only. |
| `GET /api/v2/devices` | read | Every device: `id`, `name`, `system`, `architecture`, `agent`, `tags`, `enrolled`, `last_report`, `last_asked_for_work`, `access_ended`, `restart_needed`, `pending`, `security_pending`, `blocked`, `packages`. Own devices only. |
| `GET /api/v2/devices/{id}` | read | One device, with `updates` and `asset` as well. Each update has `kind`, `name`, `installed`, `available`, `security`, `blocked`, and for one that can be installed `installing_takes` (`routine`, `restart`, `hands` or `restart-hands`) and `why`. The asset is the device's maker, model, serial number, system, kernel, firmware, processor, memory, disks and network interfaces. 404 for a device that is not its own. |
| `GET /api/v2/devices/{id}/software` | read | Every installed package on that device: `kind`, `name`, `version`. 404 for a device that is not its own. |
| `GET /api/v2/software?name=openssl` | read | Every installed package whose name contains that, on every device, with the device and the version. The name is required. Own devices only. |
| `GET /api/v2/devices/{id}` | read | One device, with `updates` and `asset` as well. Each update has `kind`, `name`, `installed`, `available`, `security`, `blocked`, `fixes` (the published vulnerabilities it fixes) and `rated` when its publisher states them, and for one that can be installed `installing_takes` (`routine`, `restart`, `hands` or `restart-hands`) and `why`. The asset is the device's maker, model, serial number, system, kernel, firmware, processor, memory, disks and network interfaces. Own devices only. |
| `GET /api/v2/patches` | read | Every pending update across every device, security fixes first, each with what installing it takes and the devices that need it. Own devices only. |
| `GET /api/v2/jobs` | read | Every job that is not a policy: `id`, `title`, `enabled`, `does`, `on`, `when`, `next`, `last_run`, `times_run`, and `last_results`, a count of its last run's devices by state. Only jobs that touch own devices alone. |
| `GET /api/v2/policies` | read | The same for policies, with `waits_for_approval_since` when one is waiting. Only policies that touch own devices alone. |
| `GET /api/v2/jobs/{id}` | read | One job or policy with `runs`: each device's run with its `state`, times, and `steps` with the output of each. 404 for one that touches other devices. |
| `GET /api/v2/tags` | read | Every tag, whether it is dynamic, its rule in words, and the devices that carry it. Only the tags own devices carry. |
| `GET /api/v2/activity?limit=100` | read | The activity record, newest first: `at`, `who`, `what`. At most 500. Not for a key for some devices only: 403. |

A run's `state` is one of `held`, `queued`, `running`, `done`, `failed`,
`aborted`, `timed-out`, `cancelled` or `skipped`.

## Doing

These need a key whose account is an operator or an admin, and that was
made for what the row says. A device that is not the key's own answers 404,
and so does a job that touches other devices. Each that
starts work answers with `{"job": "<id>", "see": "/api/v2/jobs/<id>"}`:
ask for that job to follow the run.

| Request | Needs | Does |
|---|---|---|
| `POST /api/v2/devices/{id}/check` | `check` | Has the device refresh its package lists and report what is pending. |
| `POST /api/v2/devices/{id}/install` | `install`, and `restart` if a restart is asked for | Installs on one device. The body says what: `{"updates": "security"}`, `{"updates": "all"}`, `{"updates": "match", "match": "openssl*"}`, or `{"items": [{"provider": "apt", "name": "curl"}]}`. Add `"only": "routine"` or `"only": "no-hands"` to leave what installing would need a restart or a person for, and `"restart": "if-required"` to restart afterwards if needed. |
| `POST /api/v2/devices/{id}/restart` | `restart` | Restarts the device. Its agent must have been started to allow that. |
| `POST /api/v2/jobs` | `jobs`, and what the job does | Makes a job or a policy. See below. |
| `POST /api/v2/jobs/{id}/run` | `jobs`, and what the job does | Runs a job or a policy now. |
| `POST /api/v2/jobs/{id}/approve` | `jobs`, and what the job does | Approves a policy that is waiting, which runs it. |
| `POST /api/v2/jobs/{id}/skip` | `jobs` | Tells a policy that is waiting not to run this time. |
| `POST /api/v2/jobs/{id}/enable`, `.../disable` | `jobs`; to enable, also what the job does | Turns a recurring job or a policy on or off. |

### A job or a policy

```json
{
  "title": "Routine security fixes, every night",
  "tags": ["linux"],
  "exclude_tags": ["do-not-touch"],
  "updates": "security",
  "only": "routine",
  "refresh": true,
  "policy": true,
  "schedule": "0 3 * * *",
  "window_minutes": 180,
  "min_age_days": 3,
  "exclude": ["postgresql*"],
  "approve": false,
  "rollout": "canary",
  "restart": "never"
}
```

| Field | Meaning |
|---|---|
| `title` | Required. |
| `devices`, `tags`, `exclude_tags` | Which devices: IDs, and tags. At least one device or tag. |
| `updates` | `security`, `all`, `match` (with `match`), or `none`. `items` instead names exact updates. |
| `kinds` | Only these kinds of update, such as `["apt", "container"]`. Empty means every kind. |
| `only` | `routine` or `no-hands`. |
| `refresh` | Refresh the package lists first. |
| `when` | `now` (the default), `once` (with `at`, a time), or `recurring` (with `schedule`). A policy is always recurring. |
| `schedule` | Five fields: minute, hour, day of month, month, weekday. |
| `window_minutes` | A device that has not started within this long does not start. |
| `rollout` | Empty for all at once, `serial` for one at a time, `canary` for one first. |
| `restart` | `never` (the default), `if-required` or `always`. |
| `policy`, `min_age_days`, `exclude`, `approve` | Make it a policy; wait this many days after an update first appears; never install names matching these; ask before each run. |

## Examples

Every device with a security fix pending:

```sh
curl -s -H "Authorization: Bearer $KEY" https://portal.example/api/v2/devices |
  python3 -c 'import json,sys; [print(d["name"], d["security_pending"]) for d in json.load(sys.stdin) if d["security_pending"]]'
```

Install the routine security fixes on one device and wait for the result:

```sh
JOB=$(curl -s -H "Authorization: Bearer $KEY" -d '{"updates":"security","only":"routine"}' \
  https://portal.example/api/v2/devices/$ID/install | python3 -c 'import json,sys; print(json.load(sys.stdin)["job"])')
curl -s -H "Authorization: Bearer $KEY" https://portal.example/api/v2/jobs/$JOB
```

## What is logged

Every request to the API is a line in the portal's log, with the key's
label and its owner but never the key. A request that was refused is one
line too, a warning, with the reason: `note="key the dashboard of alex,
refused: this key may not install updates"`. A request that changes something is
written at the usual level; reading is written at `debug`. What a key did
is in the activity record under its owner's name.
