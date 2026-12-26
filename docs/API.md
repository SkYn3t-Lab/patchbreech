# The API

What the portal's pages show and do, as JSON, for other programs:
dashboards, monitoring, scripts, a ticket system.

It lives under `/api/v2`. (`/api/v1` is the agents' own protocol and not
for anything else.) The portal describes it to whoever asks:

```sh
curl -s -H "Authorization: Bearer $KEY" https://portal.example/api/v2
```

A description for tools that read one, in OpenAPI 3.1, is
[openapi.json](openapi.json); the portal answers it at
`/api/v2/openapi.json`. It lists every route with its parameters, the
permission and level it needs (`x-permission`, `x-level`) and the shapes of
the answers. For an AI assistant there is `patchbreech mcp`:
[MCP.md](MCP.md).

## Keys

A program signs in with a key. (Other products call this a personal access
token.) A person makes one on their own account page, under **API keys**,
giving it a name, an optional description, its last day, its devices and
its permissions. The key is shown once; the portal keeps only a hash of it.

**A key acts as the person who made it**: under their name in the activity
record, and never with more than their role has. There is nothing a key can
do that its owner could not do on a page.

A role is a level in each area below, and a key is given, area by area, no
more than its owner's role has there: the form offers nothing else. A
person makes keys only if their role has the permission **API keys**, which
the three built-in roles have.

| The owner's role | A key of theirs may at most |
|---|---|
| viewer | read |
| operator, admin | read and write |
| a role somebody made | what that role has |

Accounts, settings, scripts and deleting anything are not in the API: those
are done on a page, by a person.

Send the key with every request:

```
Authorization: Bearer pb_0123456789ab_...
```

A key stops working when it is revoked on the account page, when its last
day has passed, when its account is turned off, and when its account is
deleted. The account page lists for each key every permission with its
level, its devices, its last day, when it was made and when it was last
used, and marks a key that ends within seven days. An account has at most
ten.

**What a key is given cannot be changed after it is made.** Make another
key with what it should have, and revoke the first.

## Permissions

The portal is divided into areas, and a key has a level in each: no access,
`read`, or `write`, which includes reading. **Every permission starts at no
access**: what a key was not given, it can neither read nor do. A
permission that a later version adds is no access for every key that
exists.

| Permission | Area | Levels | `read` lets a key | `write` lets a key also |
|---|---|---|---|---|
| `devices` | Devices and their updates | read, write | see the devices, the updates pending on each and the patches across them | have a device check for updates |
| `install` | Installing updates | write | | install updates on devices |
| `restart` | Restarting devices | write | | restart devices |
| `scripts` | Saved scripts | write | | run saved scripts on devices, as steps of a job |
| `jobs` | Jobs and policies | read, write | see jobs, policies and their runs | make, run, approve, skip, enable and disable jobs and policies |
| `inventory` | Inventory | read | see the hardware, the installed software and the running containers of each device | |
| `vulnerabilities` | Vulnerabilities | read | see the published vulnerabilities that pending updates fix | |
| `tags` | Tags | read | see the tags, their rules and the devices that carry them | |
| `activity` | Activity record | read | see who did what | |
| `overview` | Overview | read | see the Dashboard page, its counts and its charts | |

An area with nothing to change has no `write`, and one with nothing to read
has no `read`. Every endpoint below belongs to exactly one area and names
the level it needs.

Some answers hold a part that belongs to another area, and leave it out for
a key without that permission: a device's `asset` needs `inventory`, and an
update's `fixes` and `rated` need `vulnerabilities`. A device's own tags
are part of the device.

**Work that does several things needs each of them.** Whatever sets a job
going must have the permission for everything the job does: `install` for
a job that installs, `restart` for one that may restart, `scripts` for one
with a script among its steps, and `devices` at `write` for one that only
refreshes the package lists. So a key with `install` and not `restart` is
refused an install that asks for a restart afterward, and a key with
`jobs` at `write` and nothing else can make only a job that does none of
those, and can skip a policy's run or turn a job off. The API itself makes
no job with a script step, but a job made on the pages can have one, and
running it through the API needs `scripts`.

Checking, installing and restarting each answer with a job to follow.
Reading that job needs `jobs` at `read`.

A key never does more than its owner's role has **at the moment of each
request**. If the owner is given a lesser role, or their role is changed to
have less, every key of theirs has less from the next request on, whatever
it was made for, and does again what it was made for if that is given back.
If the role loses the permission to have API keys, the keys stop working.

### Which devices

A key is for every device, for the devices that carry one of some chosen
tags, or for devices chosen by name. A key for some devices only is told
nothing of the others:

- `devices`, `software`, `patches`, `vulnerabilities`, `overview` and
  `tags` leave them out and count only its own;
- asking for another device by its ID answers 404, exactly as for an ID
  that does not exist;
- it sees a job or a policy only if every device that job would touch is
  one of its own, and a job's runs on other devices are left out;
- it may make or run a job only if every device the job would touch is one
  of its own;
- it may not read the activity record, which is about every device,
  whatever its permissions.

Which devices are a key's own is looked up at each request.

A key for **tagged devices** follows its tags: a device that gains one of
them is its own from then on, and one that loses them is gone for it. A job
it makes is held to its tags for as long as the job exists, whoever runs it
later.

A key for **chosen devices** has exactly those and never another. A device
is kept by its ID, so one that is renamed stays, and another machine that
is later given the same name is not it. Such a key may make or set going
only a job that names its devices: one that chooses its devices by tag is
refused, because it would reach whatever is given the tag later.

### Until when

On the account page a key ends in 7, 30, 60 or 90 days, on a day of one's
own choosing, or never; 30 days is what the page starts with. The day after
its last day the key answers 403 to everything, and the account page marks
it as ended.

### Keys made by earlier versions

A key made before this version keeps working exactly as it did, and the
account page shows it in these terms and says how it was made.

| Made | It has |
|---|---|
| before keys had a scope | `devices`, `install`, `restart`, `scripts` and `jobs` at `write`, and `inventory`, `vulnerabilities`, `tags`, `activity` and `overview` at `read`; every device; no end |
| with a scope of chosen actions, before keys had permissions | `devices`, `jobs`, `inventory`, `vulnerabilities`, `tags`, `activity` and `overview` at `read`; `write` on `devices` for check, on `install`, `restart`, `scripts` and `jobs` for each of those it was made with; its tags, or every device; its last day |

Neither is given a permission that is added later.

### What a key is told

`GET /api/v2` tells a key what it is:

```json
{
  "patchbreech": "<the version>",
  "you": "alex",
  "key": {
    "name": "the dashboard",
    "description": "shown on the wall",
    "permissions": {"devices": "read", "install": "none", "restart": "none", "scripts": "none", "jobs": "none",
                    "inventory": "read", "vulnerabilities": "none", "tags": "none", "activity": "none", "overview": "read"},
    "devices": {"which": "tags", "tags": ["web"]},
    "ends": "2026-11-06"
  },
  "endpoints": [
    {"request": "GET /api/v2/devices", "permission": "devices", "level": "read", "allowed": true},
    {"request": "POST /api/v2/jobs", "permission": "jobs", "level": "write", "allowed": false}
  ]
}
```

`permissions` are the levels the key has at this moment, so what its
owner's role does not allow is not among them. `devices.which` is `all`,
`tags` (with `tags`) or `chosen` (with `ids`). `ends` is the last day, or
`null`. `endpoints` lists every endpoint with what it needs and whether
this key may use it now.

### Refusals

A request the key may not make is always answered 403, with one sentence
saying which permission and level it needs and what the key has:

```json
{"error": "this key needs the permission install at the level write, and has no access to it"}
{"error": "this key needs the permission jobs at the level write, and has it at the level read"}
{"error": "this key ended on 2026-11-01"}
{"error": "this key's account has the role viewer, which does not have the permission install at the level write"}
{"error": "this key's account has the role helper, which may not have API keys"}
{"error": "this key is for devices tagged web only, and this job would reach others"}
{"error": "this key is for chosen devices only, and this job chooses its devices by tag"}
{"error": "this key is for devices tagged web only, and the activity record is about every device"}
```

A device that is not one of the key's own is not a refusal: it answers 404
with `there is nothing with that ID`, as a device that does not exist does.

## Answers

Every answer is JSON. A failure is `{"error": "what went wrong"}` with a
status that says what kind:

| Status | Meaning |
|---|---|
| 200, 201 | done; 201 when something was made |
| 400 | the request is not acceptable, and the error says why |
| 401 | no key, or one that does not work |
| 403 | the key lacks a permission, or has ended: the error says which |
| 404 | there is nothing with that ID, nothing the key may know of, or no such part of the API |
| 429 | too many failed attempts from anywhere in the last minute |

Times are RFC 3339. A time that has not happened yet is `null`.

## Lists come a page at a time

An endpoint that answers a list answers at most 500 items of it, in the
list's own order. `?limit=` asks for another number, from 1 to 5000. Every
such answer has the header `X-Total-Count`, the size of the whole list.
When more follow, it also has a `Link` header naming the next page:

```
Link: </api/v2/devices?after=500&limit=500>; rel="next"
```

Ask for that address as it is, and go on until an answer has no `Link`
header. The value of `after` is the portal's own and means nothing else:
do not make one up. The body is the plain list either way, so a program
that needs only the first page reads it as before.

Each page is the list as it was when that page was asked for. While
devices report between two pages, an item can move across the boundary
and be seen twice or not at all; a program that must not miss one asks
again from the start when `X-Total-Count` changes on the way.

Paged this way: `devices`, `devices/{id}/software`, `software`,
`vulnerabilities`, `patches`, `jobs`, `policies`, `tags`, `activity`
(which answers 100 lines unless asked, 500 at most), and the list inside
the answer of `containers` (its `containers`). The short list beside it
holds 500 names at most and comes with its whole size, `devices_total`.

A page's size in bytes is another matter than its number of items. Each
vulnerability comes with every device that waits for its fix, and each
pending update with every device that needs it, so across thousands of
devices a page of 500 runs to tens of megabytes: measured on 0.71.0 with
10,000 made-up devices, a page of vulnerabilities was 57 MB and took 6.3
seconds, and a page of pending updates 19 MB and 0.8 seconds. Ask for fewer with
`?limit=`, or for `vulnerabilities?devices=count` or
`patches?devices=count`, which answer how many devices there are in
place of the devices themselves. A
`limit` that is not a number from 1 to 5000 is answered 400 and an
`error` that says so, and nothing is listed. The activity record does
the same with its own range, 1 to 500.

## Reading

"Own devices" marks what a key for some devices only gets less of.

| Request | Needs | Answers with |
|---|---|---|
| `GET /api/v2` | every key | The version, who the key is, what it has, and every endpoint with what it needs. |
| `GET /api/v2/openapi.json` | every key | The description of this API in OpenAPI 3.1, the same file as [openapi.json](openapi.json). |
| `GET /api/v2/overview` | `overview`: read | The counts at the head of the Dashboard page. `devices` is every device, and each is in one of three: `reporting`, `not_reporting` (the page's "stopped reporting": it reported, and has since missed its scans) and `waiting_for_a_first_report`. Every other count is of the devices reporting now, so a device that stopped is in none of them, whatever its last report said: `up_to_date` (every kind of update checked, nothing pending, no restart owed), `with_updates_pending`, `with_security_fixes_pending`, `needing_a_restart`, `with_something_not_checked` (the last scan could not check some kind of update) and `with_updates_waiting_too_long` (an update has been pending for as many days as the Settings page says, or longer) are devices; `policies_needing_attention` is the policies that are not doing their work, each for a reason its line on the Policies page gives; `with_updates_nothing_installs` is the devices with a pending update on the Not covered page; `updates_pending` is their pending updates, and `pending_by_kind` and `pending_by_what_installing_takes` are those same updates counted by kind and by what installing them takes, each adding up to it. `runs_last_seven_days` is the runs that `finished_cleanly`, that `did_not`, and that are `under_way_or_waiting`. Own devices only. |
| `GET /api/v2/numbers?days=30` | `overview`: read | What the Dashboard page's charts are drawn from: `from`, `to` and `numbers`, each a `day` as `2026-10-08`, a `name`, a `value` and, for a number of one tag, its `tag`. `days` is 30, 90 or 365, and 30 for anything else. A past day holds how it ended and today how things stand now. How things stood: `devices`, `reporting`, `current` (every kind of update checked, nothing pending, no restart owed), `secure` (every kind checked, no security fix pending), `restart`, `silent` (stopped reporting), `updates`, `security_updates`, `vulns`, `vuln_devices` and `vulns:` with a rating; by tag, for tags of a group, `devices`, `current` and `secure`. `reporting_only` is 1 on a day counted of the devices reporting only: on such a day a device that had stopped reporting is in `devices` and `silent` and in no other of these numbers, a tag's among them. A day without `reporting_only` is an older day, on which a device that had stopped was still counted by its last report, in `reporting` too; it is kept as it was counted. The spreadsheet of the Dashboard page holds the same numbers under the same names. How much happened: `runs:` with how the runs ended, `installed`, `install_failed`, `install_unconfirmed` (updates that were no longer listed after an install that failed or a scan that did not finish, so that nothing could say whether they were installed; counted in neither of the two before it), `restarts`, and for updates that left a device's list `left:` with a rating and the length of wait in days it was within (`0` for longer than 90), `left_days:` with a rating for the days they waited between them, and `left_longest:` for the longest. A day the portal did not count has no numbers. Not for a key for some devices only: 403. |
| `GET /api/v2/devices` | `devices`: read | Every device: `id`, `name`, `system`, `architecture`, `agent`, `tags`, `enrolled`, `last_report`, `last_asked_for_work`, `access_ended`, `access_ended_at` (only for a device whose access was ended, and the day is known; such a device is removed some days later, by a rule on the Settings page), `restart_needed`, `pending`, `security_pending`, `blocked`, `unfinished`, `packages`. `unfinished` is how many packages on the device did not finish installing: they are no updates and are in none of the three counts before it, and a device that has one is not up to date. `could_not_check` is there only when the last scan could not check some kind of update: each kind with the reason; such a device is not up to date either. Own devices only. |
| `GET /api/v2/devices/{id}` | `devices`: read | One device, with `updates` as well. Each update has `kind`, `name`, `installed`, `available`, `security`, `blocked`, and for one that can be installed `installing_takes` (`routine`, `restart`, `hands` or `restart-hands`) and `why`. With `vulnerabilities` at read, each update also has `fixes` (the published vulnerabilities it fixes) and `rated` when its publisher states them, and `exploited`, those of them attackers are known to use. A device with packages that did not finish installing also has `unfinished_packages`, each with `kind`, `name`, the `installed` version and a `detail` saying what its package manager calls its state and what to run on the machine; such a package has no version to install and is never among the `updates`. With `inventory` at read, the device also has `asset`: its maker, model, serial number, system, kernel, firmware, processor, memory, disks and network interfaces. 404 for a device that is not its own. |
| `GET /api/v2/not-covered?why=passed&name=openssl` | `devices`: read | Every pending update that nothing will install, security fixes first: `why` is `no-policy` (its device is covered by no policy), `passed` (no policy on its device takes it) or `blocked` (it cannot be installed automatically, and `blocked` holds what the machine says of it); after those come the lines whose `why` is `unknown`, which are no pending updates but what stands on a machine and no package manager knows of, with `type` `file` and the path as `name`, or `type` `windows` and the name of a program that winget matched to none of its sources. Each has `type`, `name`, `version`, `security_fix`, `devices` (on how many it waits for that reason) and `pending_since` where that is known. `why=` keeps one reason and `name=` the names that contain that. A key for some devices is answered for those devices, measured against every policy that is switched on. |
| `GET /api/v2/patches?name=openssl` | `devices`: read | Every pending update across every device, or with `name=` those whose name contains that, security fixes first, each with what installing it takes and the devices that need it, and with `fixes`, `rated` and `exploited` for a key with `vulnerabilities` at read. `devices=count` leaves the devices out and answers `devices_total`, how many of them need it, in their place; `devices=list`, or nothing, is the answer with the devices, and anything else is answered 400. Own devices only, counted or listed. |
| `GET /api/v2/devices/{id}/software` | `inventory`: read | Every installed package on that device: `kind`, `name`, `version`, and `no_source` true for a program on Windows that winget matched to none of its sources. 404 for a device that is not its own. |
| `GET /api/v2/software?name=openssl` | `inventory`: read | Every installed package whose name contains that, on every device whose access has not been ended, with the device and the version, in the order of name, kind and device. A device that has one version of a package is listed for it once. The name is required. Own devices only. |
| `GET /api/v2/containers` | `inventory`: read | What the Containers page shows. `devices`: each device that reports its running containers, with how many and a `note` when its agent said something about the list. `containers`: each running container with its `device`, `name`, `id`, `image`, `image_id`, the `system` it is built on, its `state` (`read`, `no-shell`, `no-packages` or `not-read`) with a `note` saying why, `read_at`, how many `packages` are installed inside and how many of those a limit `left_out` of the report, how many of them are out of date (`late`, null while that is not known, with `late_at` and a `late_note` saying why) and the `remedy`. Own devices only. |
| `GET /api/v2/devices/{id}/containers` | `inventory`: read | That device's running containers, as above, each with `installed`: the packages inside it, as `kind`, `name`, `version`. `reported` is false for a device that says nothing about containers. 404 for a device that is not its own. |
| `GET /api/v2/vulnerabilities?rated=important` | `vulnerabilities`: read | Every published vulnerability that a pending update fixes: `id`, `rated`, `exploited` (attackers are known to use it), `fixed_by`, and the `devices` waiting for the fix with the updates that bring it. `rated` narrows to one rating, and `rated=exploited` to those attackers are known to use, which come first in every answer. `devices=count` leaves the devices out and answers `devices_total`, how many of them wait, in their place; `devices=list`, or nothing, is the answer with the devices, and anything else is answered 400. Own devices only, counted or listed. |
| `GET /api/v2/jobs` | `jobs`: read | Every job that is not a policy: `id`, `title`, `enabled`, `does`, `on`, `when`, `next`, `last_run`, `times_run`, and `last_results`, a count of its last run's devices by state. Only jobs that touch own devices alone. |
| `GET /api/v2/policies` | `jobs`: read | The same for policies, with `waits_for_approval_since` when one is waiting. Only policies that touch own devices alone. |
| `GET /api/v2/jobs/{id}` | `jobs`: read | One job or policy with `runs`: each device's run with its `state`, times, and `steps` with the output of each. A step that installs has `items`, one for each update: `provider`, `name`, `from`, `to`, a `status` and a `detail`. The `status` is `installed`, `failed`, `blocked`, `left` or `unconfirmed`. `unconfirmed` is an update that is no longer listed after an install that reported a failure, or after which the scan did not finish, so that nothing could say whether it is on the machine; its `detail` is what the install said, and the step that holds one has the status `failed`. The `detail` of a `failed` update is its reason, 400 characters at most: what was found on the machine, how the install ended, what the installer printed about that update where it shows which lines are about which, and the end of everything it printed, cut at the front. An `installed` update whose install script reported an error has a `detail` that begins `Installed. Its install script reported an error: `, and its step is not `failed` by it. The `output` of a step that installs has, for an install that failed, the whole end of what the installer printed, cleaned of its lines of routine and of anything that looks like a secret, once for the install and not once for each update, and a line for each update installed with such an error; it is 16,000 characters at most and keeps the end. 404 for one that touches other devices. |
| `GET /api/v2/tags` | `tags`: read | Every tag, its `group` when its name has one (the part before the colon of `site:berlin`), whether it is dynamic, its rule in words, and the devices that carry it. `?group=site` leaves the tags of one group and `?group=-` those in none. Only the tags own devices carry. |
| `GET /api/v2/activity?limit=100` | `activity`: read | The activity record, newest first: `at`, `who`, `what`. 100 lines unless `limit` says otherwise, from 1 to 500, and the rest by the `Link` header as for any list; a `limit` that is not a number from 1 to 500 is answered 400. `q=` keeps the lines whose `what` holds that text and `who=` those whose `who` does, without regard to case; `since=` and `until=` are days as `2026-10-08`, both included, and one that is not such a day is answered 400. Lines are kept as long as the logs are. Not for a key for some devices only: 403. |

A run's `state` is one of `held`, `queued`, `running`, `done`, `failed`,
`aborted`, `timed-out`, `canceled` or `skipped`.

## Doing

These need a key whose owner's role has the permission as well. A device that is
not the key's own answers 404, and so does a job that touches other
devices. Each that starts work answers with
`{"job": "<id>", "see": "/api/v2/jobs/<id>"}`: ask for that job, with
`jobs` at read, to follow the run.

| Request | Needs | Does |
|---|---|---|
| `POST /api/v2/devices/{id}/check` | `devices`: write | Has the device refresh its package lists and report what is pending. |
| `POST /api/v2/devices/{id}/install` | `install`: write, and `restart`: write if a restart is asked for | Installs on one device. The body says what: `{"updates": "security"}`, `{"updates": "all"}`, `{"updates": "match", "match": "openssl*"}`, or `{"items": [{"provider": "apt", "name": "curl"}]}`. Add `"only": "routine"` or `"only": "no-hands"` to leave what installing would need a restart or a person for, and `"restart": "if-required"` to restart afterward if needed. |
| `POST /api/v2/devices/{id}/restart` | `restart`: write | Restarts the device. Its agent must have been started to allow that. |
| `POST /api/v2/jobs` | `jobs`: write, and what the job does | Makes a job or a policy. See below. |
| `POST /api/v2/jobs/{id}/run` | `jobs`: write, and what the job does | Runs a job or a policy now. |
| `POST /api/v2/jobs/{id}/approve` | `jobs`: write, and what the job does | Approves a policy that is waiting, which runs it. |
| `POST /api/v2/jobs/{id}/skip` | `jobs`: write | Tells a policy that is waiting not to run this time. |
| `POST /api/v2/jobs/{id}/enable` | `jobs`: write, and what the job does | Turns a recurring job or a policy on. |
| `POST /api/v2/jobs/{id}/disable` | `jobs`: write | Turns a recurring job or a policy off. |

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
| `order` | Tags, first to last, such as `["siem-server", "siem-agent"]`: the devices with the first finish cleanly before those with the second begin, and devices with none of them come last. |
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
name and its owner but never the key. A request that was refused is one
line too, a warning, with the reason: `note="key the dashboard of alex,
refused: this key needs the permission install at the level write, and has no
access to it"`. A request that changes something is
written at the usual level; reading is written at `debug`. What a key did
is in the activity record under its owner's name.
