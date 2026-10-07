# The API

What the portal's pages show and do, as JSON, for other programs:
dashboards, monitoring, scripts, a ticket system.

It lives under `/api/v2`. (`/api/v1` is the agents' own protocol and not
for anything else.) The portal describes it to whoever asks:

```sh
curl -s -H "Authorization: Bearer $KEY" https://portal.example/api/v2
```

## Keys

A program signs in with a key. A person makes one on their own account
page, under **API keys**, saying what it is for. The key is shown once; the
portal keeps only a hash of it.

**A key acts as the person who made it**: with their role, and under their
name in the activity record. There is nothing a key can do that its owner
could not do on a page.

| The owner's role | The key may |
|---|---|
| viewer | read everything below |
| operator, admin | also send work to devices and make and run jobs |

Accounts, settings, scripts and deleting anything are not in the API: those
are done on a page, by a person.

Send the key with every request:

```
Authorization: Bearer pb_0123456789ab_...
```

A key stops working when it is revoked on the account page, when its
account is turned off, and when its account is deleted. The account page
shows when each key was last used. An account has at most ten.

## Answers

Every answer is JSON. A failure is `{"error": "what went wrong"}` with a
status that says what kind:

| Status | Meaning |
|---|---|
| 200, 201 | done; 201 when something was made |
| 400 | the request is not acceptable, and the error says why |
| 401 | no key, or one that does not work |
| 403 | the key's account may not do this |
| 404 | there is nothing with that ID, or no such part of the API |
| 429 | too many failed attempts from anywhere in the last minute |

Times are RFC 3339. A time that has not happened yet is `null`.

## Reading

| Request | Answers with |
|---|---|
| `GET /api/v2` | The version, who the key is, and every path below. |
| `GET /api/v2/overview` | The counts on the Overview page: devices, up to date, with updates or security fixes pending, needing a restart, not reporting; pending by kind and by what installing takes; runs in the last seven days. |
| `GET /api/v2/devices` | Every device: `id`, `name`, `system`, `architecture`, `agent`, `tags`, `enrolled`, `last_report`, `last_asked_for_work`, `access_ended`, `restart_needed`, `pending`, `security_pending`, `blocked`, `packages`. |
| `GET /api/v2/devices/{id}` | One device, with `updates` and `asset` as well. Each update has `kind`, `name`, `installed`, `available`, `security`, `blocked`, `fixes` (the published vulnerabilities it fixes) and `rated` when its publisher states them, and for one that can be installed `installing_takes` (`routine`, `restart`, `hands` or `restart-hands`) and `why`. The asset is the device's maker, model, serial number, system, kernel, firmware, processor, memory, disks and network interfaces. |
| `GET /api/v2/devices/{id}/software` | Every installed package on that device: `kind`, `name`, `version`. |
| `GET /api/v2/software?name=openssl` | Every installed package whose name contains that, on every device, with the device and the version. The name is required. |
| `GET /api/v2/vulnerabilities?rated=critical` | Every published vulnerability that a pending update fixes, the most serious first: `id`, `rated` (the worst rating any publisher gave, absent when none did), `fixed_by` (the names of the updates) and `devices`, each with its `id`, `name` and the `updates` there that fix it. `rated` narrows it to `critical`, `important`, `moderate`, `low` or `not rated`. |
| `GET /api/v2/patches` | Every pending update across every device, security fixes first, each with what installing it takes and the devices that need it. |
| `GET /api/v2/jobs` | Every job that is not a policy: `id`, `title`, `enabled`, `does`, `on`, `when`, `next`, `last_run`, `times_run`, and `last_results`, a count of its last run's devices by state. |
| `GET /api/v2/policies` | The same for policies, with `waits_for_approval_since` when one is waiting. |
| `GET /api/v2/jobs/{id}` | One job or policy with `runs`: each device's run with its `state`, times, and `steps` with the output of each. |
| `GET /api/v2/tags` | Every tag, whether it is dynamic, its rule in words, and the devices that carry it. |
| `GET /api/v2/activity?limit=100` | The activity record, newest first: `at`, `who`, `what`. At most 500. |

A run's `state` is one of `held`, `queued`, `running`, `done`, `failed`,
`aborted`, `timed-out`, `cancelled` or `skipped`.

## Doing

These need a key whose account is an operator or an admin. Each that
starts work answers with `{"job": "<id>", "see": "/api/v2/jobs/<id>"}`:
ask for that job to follow the run.

| Request | Does |
|---|---|
| `POST /api/v2/devices/{id}/check` | Has the device refresh its package lists and report what is pending. |
| `POST /api/v2/devices/{id}/install` | Installs on one device. The body says what: `{"updates": "security"}`, `{"updates": "all"}`, `{"updates": "match", "match": "openssl*"}`, or `{"items": [{"provider": "apt", "name": "curl"}]}`. Add `"only": "routine"` or `"only": "no-hands"` to leave what installing would need a restart or a person for, and `"restart": "if-required"` to restart afterwards if needed. |
| `POST /api/v2/devices/{id}/restart` | Restarts the device. Its agent must have been started to allow that. |
| `POST /api/v2/jobs` | Makes a job or a policy. See below. |
| `POST /api/v2/jobs/{id}/run` | Runs a job or a policy now. |
| `POST /api/v2/jobs/{id}/approve` | Approves a policy that is waiting, which runs it. |
| `POST /api/v2/jobs/{id}/skip` | Tells a policy that is waiting not to run this time. |
| `POST /api/v2/jobs/{id}/enable`, `.../disable` | Turns a recurring job or a policy on or off. |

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
label and its owner but never the key. A request that changes something is
written at the usual level; reading is written at `debug`. What a key did
is in the activity record under its owner's name.
