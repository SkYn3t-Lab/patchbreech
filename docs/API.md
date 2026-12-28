# The API

With the API, your own programs can do what you do on the portal's pages: read
what is waiting, start jobs and change settings. Requests and answers are in
JSON.

The words used here:

- The *portal* is the patchbreech website where you see all your machines.
- A *device* is one machine the portal knows. Its *agent* is the patchbreech
  program on it, which does the work there.
- A *job* is work for devices, such as installing updates. A *policy* is a job
  that runs again and again by itself.
- A *key* is what a program signs in with.

The API is under `/api/v2`. (`/api/v1` is what the agents use to talk to the
portal; don't use it for anything else.) The portal describes the API to anybody
with a key:

```sh
curl -s -H "Authorization: Bearer $KEY" https://portal.example/api/v2
```

[openapi.json](openapi.json) describes the same API in OpenAPI 3.1, for tools
that read such a file. The portal also serves it at `/api/v2/openapi.json`. It
lists every request with its parameters, the permission and level it needs
(`x-permission`, `x-level`) and the shape of the answers. An AI assistant can use
the API through `patchbreech mcp`: see [MCP.md](MCP.md). From a terminal or a
script, use `patchbreech api`: see
[From the command line](#from-the-command-line).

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

An API key is not made through the API, and what is a person's own (a
profile, a second factor, sessions, saved views) is not in it: those are
done on a page, by that person.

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
| `scripts` | Saved scripts | read, write | see the saved scripts, the checks tied to a package and where programs come from | run saved scripts on devices, as steps of a job, and make and delete checks and where programs come from |
| `script-editing` | Writing scripts | write | | save, change and delete scripts |
| `jobs` | Jobs and policies | read, write | see jobs, policies and their runs | make, run, approve, skip, enable and disable jobs and policies, and cancel a run that waits |
| `inventory` | Inventory | read | see the hardware, the installed software and the running containers of each device | |
| `vulnerabilities` | Vulnerabilities | read | see the published vulnerabilities that pending updates fix | |
| `tags` | Tags | read, write | see the tags, their rules and the devices that carry them | make and delete tags, and set the tags of a device |
| `activity` | Activity record | read | see who did what | |
| `overview` | Overview | read | see the Dashboard page, its counts and its charts | |
| `reports` | Reports | read, write | see the reports made on a schedule, each for those who may see the page it is of | set up reports of one's own, make them now, turn them off and remove them |
| `enrollment` | Adding and removing devices | write | | add a device, and end a device's access |
| `logs` | Logs | read | read the portal's log and the log of each device | |
| `settings` | Settings | read, write | see the settings and the sign-in providers | change the settings, the sign-in providers, the names that are held and the rules about software |
| `accounts` | Accounts and roles | read, write | see the accounts and the roles | make, change and delete accounts and roles |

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

### Keys made by older versions

A key made by an older version of patchbreech keeps working as it did. The
account page shows its permissions in the words used here and says how it was
made.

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
| 409 | the request is right and cannot be done as things stand, and the error says what stands in the way |
| 429 | too many failed attempts from this address in the last minute, or ten times as many from everywhere together; or this key has made its 600 requests of the minute, and `Retry-After` says how many seconds are left of it |

No answer is to be kept by anything between the portal and the program:
each carries `Cache-Control: no-store`. A request's body is JSON, of at most
1 MB, and of 8 MB for the setup as a file.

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
A page can be large even with the usual number of items. Each vulnerability comes
with every device that waits for its fix, and each pending update with every
device that needs it. With 10,000 made-up devices, one page of 500
vulnerabilities was 57 MB and took 6.3 seconds, and one page of pending updates
was 19 MB and took 0.8 seconds. To get smaller answers, ask for fewer with
`?limit=`, or ask `vulnerabilities?devices=count` or `patches?devices=count`,
which give the number of devices in place of the devices themselves. A `limit`
that is not a number from 1 to 5000 is answered 400 with an `error` that says so,
and nothing is listed. The activity record works the same way, with a `limit`
from 1 to 500.
`error` that says so, and nothing is listed. The activity record does
the same with its own range, 1 to 500.

## Reading

"Own devices" marks what a key for some devices only gets less of.

| Request | Needs | Answers with |
|---|---|---|
| `GET /api/v2` | every key | The version, who the key is, what it has, and every endpoint with what it needs. |
| `GET /api/v2/openapi.json` | every key | The description of this API in OpenAPI 3.1, the same file as [openapi.json](openapi.json). |
| `GET /api/v2/overview` | `overview`: read | The counts at the top of the Dashboard page. See [What `overview` counts](#what-overview-counts). Own devices only. |
| `GET /api/v2/metrics` | `overview`: read | The same counts for a monitoring system, in the text format of Prometheus and not as JSON: every number's name begins with `patchbreech_` and has a line that says what it is. The pending vulnerabilities are among them for a key with `vulnerabilities` at read, and what is about the portal itself (whether it can save, when it was started, its memory, its version, how many sign-ins, keys and enrollments it refused) for a key that is for every device. [Watching the portal](PORTAL.md#watching-the-portal) has the setup. Own devices only. |
| `GET /api/v2/numbers?days=30` | `overview`: read | The figures behind the Dashboard page's charts, day by day. See [The daily numbers](#the-daily-numbers). Not for a key for some devices only: 403. |
| `GET /api/v2/devices` | `devices`: read | Every device with its counts. See [A device's fields](#a-devices-fields). Own devices only. |
| `GET /api/v2/devices/{id}` | `devices`: read | One device, with its `updates`. See [A device's fields](#a-devices-fields). 404 for a device that is not its own. |
| `GET /api/v2/patching-times?days=90&tag=site:berlin` | `overview`: read | How much of what fixes a vulnerability was installed by its deadline and how long it took. `cells` has one for each `urgency` (`exploited`, `critical`, `high`, `medium`, `low`, `not rated`) and `importance` (`low`, `moderate`, `high`) in which something was counted: `fixed`, `mean_days`, `median_days`, `by_deadline_percent`, and of what waits `open`, `late` and, of the late ones, `held`. |
| `GET /api/v2/not-covered?why=passed&name=openssl` | `devices`: read | Every pending update that nothing will install. See [Updates nothing will install](#updates-nothing-will-install). |
| `GET /api/v2/patches?name=openssl` | `devices`: read | Every pending update across every device, or with `name=` those whose name contains that, security fixes first, each with what installing it takes and the devices that need it, and with `fixes`, `rated`, `exploited`, `epss` and `epss_percentile` for a key with `vulnerabilities` at read. `devices=count` leaves the devices out and answers `devices_total`, how many of them need it, in their place; `devices=list`, or nothing, is the answer with the devices, and anything else is answered 400. Own devices only, counted or listed. |
| `GET /api/v2/devices/{id}/software` | `inventory`: read | Every installed package on that device: `kind`, `name`, `version`, and `no_source` true for a program on Windows that winget matched to none of its sources. 404 for a device that is not its own. |
| `GET /api/v2/software?name=openssl` | `inventory`: read | Every installed package whose name contains that, on every device whose access has not been ended, with the device and the version, in the order of name, kind and device. A device that has one version of a package is listed for it once. The name is required. Own devices only. |
| `GET /api/v2/containers` | `inventory`: read | What the Containers page shows. `devices`: each device that reports its running containers, with how many and a `note` when its agent said something about the list. `containers`: each running container with its `device`, `name`, `id`, `image`, `image_id`, the `system` it is built on, its `state` (`read`, `no-shell`, `no-packages` or `not-read`) with a `note` saying why, `read_at`, how many `packages` are installed inside and how many of those a limit `left_out` of the report, how many of them are out of date (`late`, null while that is not known, with `late_at` and a `late_note` saying why) and the `remedy`. Own devices only. |
| `GET /api/v2/devices/{id}/containers` | `inventory`: read | That device's running containers, as above, each with `installed`: the packages inside it, as `kind`, `name`, `version`. `reported` is false for a device that says nothing about containers. 404 for a device that is not its own. |
| `GET /api/v2/vulnerabilities?rated=important` | `vulnerabilities`: read | Every published vulnerability that a pending update fixes. See [The list of vulnerabilities](#the-list-of-vulnerabilities). Own devices only, counted or listed. |
| `GET /api/v2/jobs` | `jobs`: read | Every job that is not a policy: `id`, `title`, `enabled`, `does`, `on`, `when`, `next`, `last_run`, `times_run`, and `last_results`, a count of its last run's devices by state. Only jobs that touch own devices alone. |
| `GET /api/v2/policies` | `jobs`: read | The same for policies, with `waits_for_approval_since` when one is waiting, `made_by` and `approved_by`. Only policies that touch own devices alone. |
| `GET /api/v2/jobs/{id}` | `jobs`: read | One job or policy with its `runs`. See [A job's runs](#a-jobs-runs). 404 for one that touches other devices. |
| `GET /api/v2/tags` | `tags`: read | Every tag, its `group` when its name has one (the part before the colon of `site:berlin`), whether it is dynamic, its rule in words, and the devices that carry it. `?group=site` leaves the tags of one group and `?group=-` those in none. Only the tags own devices carry. |
| `GET /api/v2/activity?limit=100` | `activity`: read | The activity record, newest first: `at`, `who`, `what`. 100 lines unless `limit` says otherwise, from 1 to 500, and the rest by the `Link` header as for any list; a `limit` that is not a number from 1 to 500 is answered 400. `q=` keeps the lines whose `what` holds that text and `who=` those whose `who` does, without regard to case; `since=` and `until=` are days as `2026-10-08`, both included, and one that is not such a day is answered 400. Lines are kept as long as the logs are. Not for a key for some devices only: 403. |

A run's `state` is one of `held`, `queued`, `running`, `done`, `failed`,
`aborted`, `timed-out`, `canceled` or `skipped`.

### What `overview` counts

`devices` is every device. Each device is in one of three groups:

- `reporting`;
- `not_reporting`: the page's "stopped reporting". It reported before and has
  since missed its scans;
- `waiting_for_a_first_report`.

Every other count covers only the devices that are reporting now. A device that
stopped reporting is in none of them, whatever its last report said.

| Field | What it counts |
|---|---|
| `up_to_date` | Devices where every kind of update was checked, nothing is pending and no restart is owed. |
| `with_updates_pending` | Devices with updates pending. |
| `with_security_fixes_pending` | Devices with security fixes pending. |
| `needing_a_restart` | Devices that need a restart. |
| `with_something_not_checked` | Devices whose last scan could not check some kind of update. |
| `with_updates_waiting_too_long` | Devices with an update pending for as many days as the Settings page says, or longer. |
| `policies_needing_attention` | Policies that are not doing their work, each for the reason its line on the Policies page gives. |
| `with_updates_nothing_installs` | Devices with a pending update on the Not covered page. |
| `updates_pending` | The pending updates of those devices. |
| `pending_by_kind` | The same updates counted by kind. It adds up to `updates_pending`. |
| `pending_by_what_installing_takes` | The same updates counted by what installing them takes. It adds up to `updates_pending`. |
| `runs_last_seven_days` | The runs that `finished_cleanly`, that `did_not`, and that are `under_way_or_waiting`. |

### The daily numbers

The answer to `numbers` holds `from`, `to` and `numbers`. Each number has a `day`
such as `2026-10-08`, a `name`, a `value` and, for a number about one tag, its
`tag`. `days` is 30, 90 or 365; any other value means 30. A past day holds how it
ended, and today how things stand now.

Numbers that say how things stood:

- `devices` and `reporting`;
- `current`: every kind of update checked, nothing pending, no restart owed;
- `secure`: every kind checked, no security fix pending;
- `restart`, and `silent` (stopped reporting);
- `updates`, `security_updates`, `vulns` and `vuln_devices`;
- `vulns:` followed by a rating;
- by tag, for tags of a group: `devices`, `current` and `secure`.

`reporting_only` is 1 on a day that counts only the devices that were reporting.
On such a day, a device that had stopped reporting is in `devices` and `silent`
and in none of the other numbers above, a tag's among them. A day without
`reporting_only` is older: a device that had stopped was still counted by its
last report, in `reporting` too, and the day is kept as it was counted.

The spreadsheet of the Dashboard page holds the same numbers under the same
names.

Numbers that say how much happened:

- `runs:` followed by how the runs ended;
- `installed`, `install_failed` and `restarts`;
- `install_unconfirmed`: updates that were no longer listed after an install that
  failed or a scan that did not finish, so nothing could say whether they were
  installed. They are counted in neither `installed` nor `install_failed`;
- for updates that left a device's list: `left:` with a rating and the length of
  the wait in days it was within (`0` for longer than 90), `left_days:` with a
  rating for the days they waited between them, and `left_longest:` for the
  longest.

A day the portal did not count has no numbers.

### A device's fields

Each device in `devices` has `id`, `name`, `system`, `architecture`, `agent`,
`tags`, `enrolled`, `last_report`, `last_asked_for_work`, `access_ended`,
`restart_needed`, `pending`, `security_pending`, `blocked`, `unfinished` and
`packages`.

- `access_ended_at` is there only for a device whose access was ended, when the
  day is known. Such a device is removed some days later, by a rule on the
  Settings page.
- `unfinished` is how many packages on the device did not finish installing. They
  are not updates and are in none of the three counts before it. A device that
  has one is not up to date.
- `could_not_check` is there only when the last scan could not check some kind of
  update. It gives each kind with the reason. Such a device is not up to date
  either.

`devices/{id}` gives the same, and `updates`. Each update has `kind`, `name`,
`installed`, `available`, `security` and `blocked`. One that can be installed
also has `installing_takes` (`routine`, `restart`, `hands` or `restart-hands`;
"hands" means that somebody should be there) and `why`.

With `vulnerabilities` at read, each update also has:

- `fixes`, the published vulnerabilities it fixes, and `rated`, when its
  publisher states them;
- `exploited`, those of them that attackers are known to use;
- `epss` with `epss_percentile`, the highest likelihood among them of being
  attacked in the next 30 days.

A device with packages that did not finish installing also has
`unfinished_packages`. Each has `kind`, `name`, the `installed` version and a
`detail` that says what its package manager calls its state and what to run on
the machine. Such a package has no version to install and is never among the
`updates`.

With `inventory` at read, the device also has `asset`: its maker, model, serial
number, system, kernel, firmware, processor, memory, disks and network
interfaces.

### Updates nothing will install

`not-covered` lists security fixes first. `why` says why an update stays:

| `why` | Meaning |
|---|---|
| `no-policy` | No policy covers its device. |
| `passed` | No policy on its device takes it. |
| `blocked` | It cannot be installed automatically. `blocked` holds what the machine says about it. |

After those come the lines whose `why` is `unknown`. These are not pending
updates: they are things on a machine that no package manager knows about, with
`type` `file` and the path as `name`, or `type` `windows` and the name of a
program that winget matched to none of its sources.

Each line has `type`, `name`, `version`, `security_fix`, `devices` (on how many
devices it waits for that reason) and `pending_since` where that is known. `why=`
keeps one reason and `name=` the names that contain that text. A key for some
devices is answered for those devices, measured against every policy that is
switched on.

### The list of vulnerabilities

Each has `id`, `rated`, `exploited` (attackers are known to use it), `epss` (how
likely it is to be attacked in the next 30 days, from 0 to 1),
`epss_percentile` (the share of all vulnerabilities that score as low or lower),
`fixed_by`, and the `devices` waiting for the fix with the updates that bring it.
`epss` and `epss_percentile` are left out when it has no score.

- `rated` keeps one rating. `rated=exploited` keeps those attackers are known to
  use.
- The ones attackers are known to use come first, then the worst rated, and the
  likeliest first among those rated alike. `by=likelihood` puts the highest
  `epss` first instead.
- `devices=count` leaves the devices out and answers `devices_total`, how many of
  them wait, in their place. `devices=list`, or nothing, is the answer with the
  devices. Anything else is answered 400.

### A job's runs

The answer holds `runs`: each device's run with its `state`, times, and `steps`
with the output of each. A step that installs has `items`, one for each update,
with `provider`, `name`, `from`, `to`, a `status` and a `detail`.

| `status` | Meaning |
|---|---|
| `installed` | The update was installed. |
| `failed` | It was not installed. |
| `blocked` | It cannot be installed automatically. |
| `left` | It was left out. |
| `unconfirmed` | It is no longer listed after an install that reported a failure, or after which the scan did not finish, so nothing could say whether it is on the machine. Its `detail` is what the install said, and its step has the status `failed`. |

The `detail` of a `failed` update is its reason, 400 characters at most: what was
found on the machine, how the install ended, what the installer printed about
that update (where it shows which lines are about which), and the end of
everything it printed, cut at the front. An `installed` update whose install
script reported an error has a `detail` that begins
`Installed. Its install script reported an error: `, and its step is not `failed`
because of it.

The `output` of a step that installs has, for an install that failed, the whole
end of what the installer printed, without its routine lines and without anything
that looks like a secret. That appears once for the install, not once for each
update. It also has a line for each update installed with such a script error.
The `output` is 16,000 characters at most and keeps the end.

## Doing

These need a key whose owner's role has the permission as well. A device that is
not the key's own answers 404, and so does a job that touches other
devices. Each that starts work answers with
`{"job": "<id>", "see": "/api/v2/jobs/<id>"}`: ask for that job, with
`jobs` at read, to follow the run. Where the portal's settings ask for a second
person, a job on that many devices answers with `waits_for` as well, and starts
once somebody else has approved it.

| Request | Needs | Does |
|---|---|---|
| `POST /api/v2/devices/{id}/check` | `devices`: write | Has the device refresh its package lists and report what is pending. |
| `POST /api/v2/devices/{id}/install` | `install`: write, and `restart`: write if a restart is asked for | Installs on one device. The body says what: `{"updates": "security"}`, `{"updates": "all"}`, `{"updates": "match", "match": "openssl*"}`, or `{"items": [{"provider": "apt", "name": "curl"}]}`. Add `"only": "routine"` or `"only": "no-hands"` to leave what installing would need a restart or a person for, and `"restart": "if-required"` to restart afterward if needed. |
| `POST /api/v2/devices/{id}/restart` | `restart`: write | Restarts the device. Its agent must have been started to allow that. |
| `POST /api/v2/jobs` | `jobs`: write, and what the job does | Makes a job or a policy. See below. |
| `PUT /api/v2/jobs/{id}/people` | `jobs`: write | Says who is told of a job or a policy and who co-owns it: `{"tell_by_mail": ["ada"], "tell_webhooks": ["Operations channel"], "co_owners": ["bo"]}`. A list that is not given stays; an empty one names nobody. |
| `POST /api/v2/jobs/{id}/run` | `jobs`: write, and what the job does | Runs a job or a policy now. |
| `POST /api/v2/jobs/{id}/approve` | `jobs`: write, and what the job does | Approves a job or a policy that is waiting, which runs it. 400 when the run waits for a second person and the key's owner made the job, asked for the run or changed a script it uses. |
| `POST /api/v2/jobs/{id}/skip` | `jobs`: write | Tells a job or a policy that is waiting not to run this time. |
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
| `software` | Software to install, uninstall or roll back on each device, before any update: a list such as `[{"do": "uninstall", "source": "apt", "name": "curl"}]`. `do` is `install`, `uninstall` or `rollback`; `source` is `apt`, `dnf`, `yum`, `zypper`, `rpm`, `apk`, `pacman`, `opkg`, `pkg`, `snap`, `flatpak`, `winget` or `windows`; `version` is optional. Needs `install` at write, and each device's agent must have been started with `--allow-software`. On the command line: `--software "uninstall\|apt\|curl"`. |
| `when` | `now` (the default), `once` (with `at`, a time), or `recurring` (with `schedule`). A policy is always recurring. |
| `schedule` | Five fields: minute, hour, day of month, month, weekday. |
| `window_minutes` | A device that has not started within this long does not start. |
| `rollout` | Empty for all at once, `serial` for one at a time, `canary` for one first. |
| `order` | Tags, first to last, such as `["siem-server", "siem-agent"]`: the devices with the first finish cleanly before those with the second begin, and devices with none of them come last. |
| `restart` | `never` (the default), `if-required` or `always`. |
| `policy`, `min_age_days`, `exclude`, `approve` | Make it a policy; wait this many days after an update first appears; never install names matching these; ask before each run. |

## Changing the fleet

These change which devices there are and how they are told apart, where the
requests above start work on them. Each is written into the activity record
under the name of the account whose key it is.

A tag decides which policies reach a device, and which devices a key for
tagged devices is for; a token lets any machine join. So **a key that is for
some devices only is refused every request here but two**: it may end the
access of a device of its own, and cancel a run of a job it may see.

| Request | Needs | Does |
|---|---|---|
| `POST /api/v2/tags/from-file` | `tags`: write | Reads a device list: `{"csv": "web-01,web,site:berlin\n", "apply": false}`. Answers `changes`, `new_tags`, `unchanged` and `problems` (each line that could not be read, by its number). With `apply` true it sets the tags: at once on devices that are there, and on the others when they enroll under that name. |
| `GET /api/v2/expected-devices` | `tags`: read | The names from device lists that no device has yet, with the tags each will get. |
| `DELETE /api/v2/expected-devices/{name}` | `tags`: write | Forgets the tags waiting for that name. |
| `POST /api/v2/tags` | `tags`: write | Makes a tag. `{"name": "site:berlin"}` is one put on devices by hand. With `"by_rule": true` the tag is on every device its rule fits, and the rule is what else is given: `os`, `arch`, `device_name` (a pattern such as `web-*`), `kind` (a kind of update the device has, such as `apt`), and `security`, `pending`, `restart`, `clean` as true (a security fix pending, anything pending, a restart needed, nothing pending), and `impact` (`routine`, `restart`, `hands` or `restart-hands`: an update of that class is pending). Answers 201 with the tag. |
| `PUT /api/v2/tags/{name}` | `tags`: write | Says how important a tag's devices are and in how many days security fixes have to be in there: `{"importance": "high", "days_critical": 7}`, with `days_exploited`, `days_high`, `days_medium` and `days_low` beside it. What is not sent stays, and 0 goes back to the portal's own deadline. |
| `DELETE /api/v2/tags/{name}` | `tags`: write | Deletes a tag, which takes it off every device. 409 while a job puts its devices in order by the tag or a hold names it. |
| `PUT /api/v2/devices/{id}/tags` | `tags`: write | Replaces the tags put on one device by hand: `{"tags": ["site:berlin", "web"]}`, and `{"tags": []}` takes all off. A tag made by a rule is refused. Answers with `tags`, everything the device carries, and `manual`. |
| `POST /api/v2/tags/{name}/devices` | `tags`: write | Puts one tag on many devices or takes it off them: `{"devices": ["<id>", "<id>"], "on": true}`, 2000 at most. Answers with `changed`, how many did not have it that way already. |
| `POST /api/v2/devices/{id}/end` | `enrollment`: write | Ends a device's access for good: its agent is refused from then on, and the machine has to be added again to come back. Its record stays. |
| `GET /api/v2/enrollment-tokens` | `enrollment`: write | The tokens in force that let machines join: `id`, `label`, `by`, `uses`, `used`, `expires`, `tags`. Never a token itself: the portal keeps only its hash. |
| `POST /api/v2/enrollment-tokens` | `enrollment`: write | Makes a token and answers it this once, as `token`. `{}` is a token for one device that lasts as long as the Settings page says; `{"label": "the Berlin site", "uses": 40, "hours": 72, "tags": ["site:berlin"]}` adds up to forty machines within three days and gives each that tag. `patchbreech api create-enrollment-token --file FILE`, and the tool of that name, write the token to that file for its owner alone and leave it out of what they answer. |
| `DELETE /api/v2/enrollment-tokens/{id}` | `enrollment`: write | Withdraws a token at once. The machines it added stay. |
| `POST /api/v2/runs/{id}/cancel` | `jobs`: write | Calls off one device's run of a job, by the run's `id` in the job's `runs`, while no device has started it. 409 for a run that has started or ended. |

A token is a secret for as long as it is in force: whoever holds it adds a
machine that then takes the portal's work. The commands print one to
standard output for a script to take; the tools for an AI assistant can list
and withdraw tokens and cannot make one, so that none ends up in a
conversation.

## What an administrator arranges

Saved scripts, the names that nothing installs, the rules about software, the
checks tied to a package, and where a program comes from that no package
manager knows. Each request needs what its page needs and is refused for the
reason the page's form would give, in the form's words. All of it is kept for
the whole fleet, so **a key that is for some devices only is refused every
request here**. Each change is written into the activity record under the
name of the account whose key it is.

| Request | Needs | Does |
|---|---|---|
| `GET /api/v2/scripts` | `scripts`: read | The saved scripts without their text: `id`, `name`, `shell`, `updated`, and `size`, the length of the text. |
| `GET /api/v2/scripts/{id}` | `scripts`: read | One script, with its text as `body`. |
| `POST /api/v2/scripts` | `script-editing`: write | Saves a new script: `{"name": "restart nginx", "shell": "sh", "body": "systemctl restart nginx"}`. `shell` is `sh` unless it is `powershell`. Answers the script with its `id`. |
| `PUT /api/v2/scripts/{id}` | `script-editing`: write | Replaces a script's name, shell and text. Every job and check that runs it runs the new text from then on. |
| `DELETE /api/v2/scripts/{id}` | `script-editing`: write | Deletes a script. 409 while a check tied to a package runs it. |
| `GET /api/v2/held` | `devices`: read | The names that nothing installs: `id`, `pattern`, `tag` or `device` when it is not for every device, `why`, `by`, `made`, and for a limit `limit_name`, `limit_device` and `limit_version`. |
| `POST /api/v2/held` | `settings`: write | Holds updates of a name or of names that fit a pattern: `{"pattern": "postgresql-*", "tag": "database", "why": "the upgrade is planned for March"}`. With `limit_name` and `limit_device` it holds only what is newer than that is on that device, and `"review": "2027-03-31"` is the day somebody is to look at it again. |
| `PUT /api/v2/held/{id}` | `settings`: write | Says anew why something is held and when to look at it again: `{"why": "waits for version 9", "review": "2027-03-31"}`. What is not sent stays, and an empty `review` is never. |
| `DELETE /api/v2/held/{id}` | `settings`: write | Lets go of a hold. |
| `GET /api/v2/software-rules` | `inventory`: read | The rules about software: `id`, `name`, `kind`, `pattern`, `must`, `version`, `tag`. |
| `POST /api/v2/software-rules` | `settings`: write | Makes a rule: `{"pattern": "telnetd", "must": "absent"}`. `must` is `absent`, `present`, or `atleast` with a `version`. A rule finds and reports, and changes no device. |
| `DELETE /api/v2/software-rules/{id}` | `settings`: write | Deletes a rule and what it found. |
| `GET /api/v2/package-checks` | `scripts`: read | The checks tied to a package: `id`, `name`, `package`, `tag` or `device`, `script`, `repair`, `by`, `made`. |
| `POST /api/v2/package-checks` | `scripts`: write | Makes a check: `{"name": "nginx still answers", "package": "nginx*", "script": "<a script's id>", "repair": "<a script's id>"}`. It runs at once on the devices that have the package, and again after each update of it. |
| `DELETE /api/v2/package-checks/{id}` | `scripts`: write | Deletes a check. |
| `POST /api/v2/package-checks/{id}/run` | `scripts`: write | Sends a check to its devices again. |
| `GET /api/v2/vendor-releases` | `scripts`: read | Where each program comes from that no package manager knows, with every field it was saved with, and `by` and `made`. |
| `POST /api/v2/vendor-releases` | `scripts`: write | Says where a program comes from: `{"name": "gh", "path": "/usr/local/bin/gh", "repo": "cli/cli", "file": "gh_{version}_linux_amd64.tar.gz", "sum": "gh_{version}_checksums.txt"}`, with `tag` or `device` when it is not for every device. The fields are those of the page's form ([PORTAL.md](PORTAL.md), "Programs from their maker's release page"). An `id` in the request is not taken: the portal names it. |
| `PUT /api/v2/vendor-releases/{id}` | `scripts`: write | Replaces the whole definition. |
| `DELETE /api/v2/vendor-releases/{id}` | `scripts`: write | Deletes the definition. The program stays on the devices and nothing updates it any more. |

**What these can do.** A saved script is run by jobs and checks with the
rights of the agent, which is root or the system account, and where a program
comes from names what agents download and install with the same rights. So a
key with `script-editing` or with `scripts` at `write` can have its own code
run on every device whose agent allows scripts. Only an account whose role
has those permissions can make such a key, and each of these requests is
marked as destructive for an AI assistant, which is what tells a client to
ask its person before it sends one.

**A key made before 26.12.22 that holds `scripts` at `write`** was made to run
saved scripts as steps of a job and nothing else. It can also see the saved
scripts, and make, run and delete the checks and the definitions above, as its
account can on the pages. If that is more than its program should do, revoke it
and make a key without `scripts`. No key made before 26.12.22 holds
`script-editing` or `settings`.

## The portal itself: settings, logs and reports

What the Settings, Logs and Reports pages do. None of it is one device's, so
**a key that is for some devices only is refused every request here**.
`settings` and `logs` are permissions of an administrator's role, so a key of
another account cannot hold them. No key made before 26.12.25 holds `settings`
at `read`, `logs` or `reports`.

| Request | Needs | Does |
|---|---|---|
| `GET /api/v2/settings` | `settings`: read | Every setting: its `key`, the `group` and `label` the Settings page shows it under, its `value` and its `default` as text, `changed`, and what it can be: `least` and `most` for a number, `choices` for one of several. The mail password is no setting: the portal reads it from a file. |
| `PUT /api/v2/settings/{key}` | `settings`: write | Sets one setting: `{"value": "8"}`, always as text. It is checked as the page checks it and is in force at once. Answers that setting as it then stands. 404 for a key that is no setting. |
| `POST /api/v2/settings/reset` | `settings`: write | Puts every setting back to its default, those of mail among them. Answers every setting. |
| `POST /api/v2/settings/mail-test` | `settings`: write | Sends a test message through the mail settings to the address of the account the key is of, and answers `to` and `did`. 502 with the mail server's own words when it was not sent. |
| `GET /api/v2/logs?of=&day=&level=&limit=` | `logs`: read | Lines of the portal's own log, or with `of`, a device's ID, of that device's, oldest first, as `lines`. `day` is a day such as `2026-10-08`, or `now` for what the portal holds in memory, the last hour or so; without one, `now` for the portal and the newest day for a device. `level` is the least severe to give: `debug`, `info` unless said, `warn` or `error`. At most `limit` lines, the newest, and never more than 2000. `days` names the days there are. |
| `GET /api/v2/reports` | `reports`: read | The reports made on a schedule, of the pages this key may read, a page at a time: `id`, `name`, `owner`, `mine` (whether it is of the account the key is of), `page`, `query`, `every`, `weekday`, `day`, `hour`, `keep`, `off`, `mail`, `attach`, `created`, `last`, `problem`, `mail_problem`, and `made`: when each spreadsheet was made, its lines and its size. The spreadsheets themselves are downloaded from the Reports page. |
| `GET /api/v2/goals` | `reports`: read | The goals with a date: `name`, `what`, `tag`, `due`, and how far along each is, as `devices`, `clear` and `never_reported`. A key for some devices is counted over those alone. |
| `POST /api/v2/goals` | `reports`: write | Sets one: `{"name": "critical before March", "what": "critical", "due": "2027-03-01"}`. `what` is `critical`, `security` or `exploited`; `tag` limits it to the devices with that tag. |
| `DELETE /api/v2/goals/{id}` | `reports`: write | Removes one. |
| `POST /api/v2/reports` | `reports`: write | Sets up a report for the account the key is of: `{"name": "patches every Monday", "page": "/patches", "every": "week", "weekday": 1, "hour": 6}`. `page` is `/` (the devices), `/patches`, `/vulnerabilities`, `/inventory`, `/inventory/software`, `/containers`, `/activity` or `/support`, and the key has to be able to read it. `query` narrows it as the page's address does after the question mark. `every` is `day`, `week` (with `weekday`, 0 for Sunday to 6 for Saturday) or `month` (with `day`, 1 to 28). `hour`, 0 to 23 by the portal's clock, has to be given. `keep` is how many of what it made are kept, 14 unless said, and `mail` mails each to the account's address, with the spreadsheet attached when `attach` is true. Answers the report, 201. |
| `POST /api/v2/reports/{id}/{action}` | `reports`: write | `{action}` is `now`, `off` or `on`: makes a report of the account's own at once, or turns it off or on. Answers the report as it then stands. |
| `DELETE /api/v2/reports/{id}` | `reports`: write | Removes a report of the account's own, with everything it made. |

## Accounts, roles and sign-in providers

What the Accounts, Roles and Sign-in providers pages do. Every request is
held to what the account the key is of could do on the page: it gives no
role that holds more than its own, changes no account whose role holds more
than its own, never its own account's rights, password or address, and never
leaves the portal without an administrator. **A key with `accounts` at `write` can make an account with
any role its own account could give, so it is worth as much as that
account**: only an account whose role has `accounts` can make such a key,
and every one of these requests is marked as destructive for an AI
assistant. A key that is for some devices only is refused all of them. No
key made before 26.12.26 holds `accounts`.

A password is sent in the body, over TLS. The commands and the tools never
take one typed: `--password-file` names a file on the machine they run on,
and its first line is sent. An API key is never made through the API, and
what is a person's own (a profile, a second factor, sessions, saved views)
stays with that person's browser.

| Request | Needs | Does |
|---|---|---|
| `GET /api/v2/accounts` | `accounts`: read | The accounts, a page at a time: `name`, `role`, `email`, `display`, `off` (may not sign in), `second_factor`, `signs_in_through` (the IDs of the sign-in providers it is connected to), `kept_by` (the ID of the provider that made it or keeps it by SCIM, when one does), `keys` (how many API keys it has), `created`, `self` (the key's own account) and `mine` (the key's account may change it). Never a password, a hash or a key. |
| `POST /api/v2/accounts` | `accounts`: write | Makes an account: `{"name": "kim", "role": "viewer", "password": "...", "email": "kim@example.com"}`. The password is held to what the Accounts page holds it to. Answers the account, 201. |
| `POST /api/v2/accounts/{name}/{change}` | `accounts`: write | `{change}` is `role` or `email`, with `{"value": "..."}`, or `disable`, `enable`, `sign-out`, `second-factor-off` or `sso-off`, with nothing. Turning an account off signs it out, and `sign-out` does that alone. Answers the account as it then stands. |
| `POST /api/v2/accounts/sign-out` | `accounts`: write | Signs every browser out, so that everybody has to sign in again; an account whose role holds more than the key's account is left. API keys go on working. Answers `{"browsers": 12}`. |
| `PUT /api/v2/accounts/{name}/password` | `accounts`: write | Sets the password: `{"password": "..."}`. Signs the account out everywhere. Answers the account. |
| `DELETE /api/v2/accounts/{name}` | `accounts`: write | Deletes an account, with its keys, its saved views and its reports. |
| `GET /api/v2/roles` | `accounts`: read | Every role: `name`, `about`, `grants` (for each permission it holds, `read` or `write`), `built_in` for viewer, operator and admin, and `accounts`, how many have it. |
| `POST /api/v2/roles` | `accounts`: write | Makes a role: `{"name": "auditor", "about": "reads everything", "grants": {"devices": "read", "activity": "read"}}`. Answers the role, 201. |
| `PUT /api/v2/roles/{name}` | `accounts`: write | Replaces a role's `about` and `grants` whole. Every account that has it has the new rights at once. The built-in roles cannot be changed. |
| `DELETE /api/v2/roles/{name}?move_to=` | `accounts`: write | Deletes a role. When accounts have it, `move_to` names the role they are given in the same step. |
| `GET /api/v2/sign-in-providers` | `settings`: read | The identity providers people can sign in through: `id`, `name`, `kind` (`oidc` or `saml`), `off`, and `issuer`, `client` and `secret` for OpenID Connect or `metadata` for SAML. `secret` is the NAME of a file in the portal's folder of secrets, never the secret. |
| `PUT /api/v2/sign-in-providers/{id}/group-roles` | `accounts`: write | Says whether the provider's sign-ins make accounts and which groups give which roles: `{"create": true, "groups_claim": "groups", "group_roles": "patching = operator\nit = admin", "group_administrators": true}`. All four are set together. `group_roles` is lines of `group = role`, and the first line that names one of a person's groups counts; `group_administrators` has to be true for a role that manages accounts. |
| `POST /api/v2/sign-in-providers` | `settings`: write | Adds a provider: `{"id": "okta", "name": "Okta", "kind": "oidc", "issuer": "https://login.example.com", "client": "0oa...", "secret": "okta"}`, or with `"kind": "saml"` and `metadata`. Answers the provider, 201. |
| `PUT /api/v2/sign-in-providers/{id}` | `settings`: write | Replaces a provider's settings. Its kind cannot be changed, and another issuer or metadata address ends every account's connection to it. |
| `DELETE /api/v2/sign-in-providers/{id}` | `settings`: write | Removes a provider, and every account's connection to it. |
| `GET /api/v2/sign-in-providers/{id}/accounts` | `accounts`: read | Whether the provider makes accounts by SCIM 2.0: `address` (where its requests go), `role` (what a new account gets), `says_role` (the provider may say another), `accounts` (how many it keeps), `by` and `made`. 404 when it makes none. |
| `PUT /api/v2/sign-in-providers/{id}/accounts` | `accounts`: write | Lets the provider make accounts, or changes what it may do: `{"role": "viewer", "says_role": false, "new_token": false}`. The first time, and with `new_token`, the answer holds `token`, which is in no other answer: the provider needs it. A command writes it to a file with `--file`. |
| `DELETE /api/v2/sign-in-providers/{id}/accounts` | `accounts`: write | Ends the token. The accounts it made stay. |

## Webhooks

[Webhooks](PORTAL.md#webhooks) are the addresses the portal calls when
something happens. A webhook's address is a secret: it is in a file on the
portal's machine, and `file` is that file's name.

| Request | Permission | What it does |
|---|---|---|
| `GET /api/v2/webhooks` | `settings`: read | Every webhook: what it is told of, `last_called`, `last_problem` when the last call was not taken, how many calls are `waiting`, and `cannot_be_called` with what is missing. |
| `POST /api/v2/webhooks` | `settings`: write | Adds one: `{"name": "Operations channel", "file": "ops-channel", "form": "chat", "events": ["job.finished", "update.critical"]}`. `form` is `json`, `chat` or `teams`. |
| `PUT /api/v2/webhooks/{id}` | `settings`: write | Changes one. What is not sent stays. `"off": true` drops the calls that wait. |
| `POST /api/v2/webhooks/{id}/test` | `settings`: write | Calls it at once with a test. 502 says that it was not taken, and why. |
| `DELETE /api/v2/webhooks/{id}` | `settings`: write | Deletes one, with the calls that wait for it. |

## The setup as a file

What a person set up on the portal can be read as one JSON document, kept in
a file, looked over there as any other change is, and applied: to the same
portal, or to another.

| Request | Permission | What it does |
|---|---|---|
| `GET /api/v2/setup` | `settings`: read | The document: `settings`, `roles`, `tags` with their rules, `scripts` with their text, `held`, `software_rules`, `package_checks`, `vendor_releases`, `webhooks` and `jobs`, which are the jobs and policies on a schedule. A section the key may not read is left out and named in `left_out`. |
| `PUT /api/v2/setup?dry_run=&prune=` | `settings`: write | Makes the portal hold what a document says, and answers `changes`: each with its `section`, its `name`, what was done (`did`: `add`, `change` or `delete`) and the `fields` that differed. `dry_run=true` changes nothing and answers the same. `not_in_file` is what the portal has in the document's sections and the document does not name; `prune=true` deletes it. |

```sh
patchbreech api export-setup > fleet.json
# change fleet.json, and have the change looked over
patchbreech api apply-setup --setup fleet.json --dry-run
patchbreech api apply-setup --setup fleet.json
```

With Ansible, `tools/ansible/example.yml` applies the same file through the
module `patchbreech_setup` beside it, and `--check --diff` lists what would
change. With Terraform or OpenTofu, `tools/terraform` is a module that applies
the file whenever it has changed:

```hcl
module "patchbreech" {
  source       = "github.com/SkYn3t-Lab/patchbreech//tools/terraform"
  portal       = "https://portal.example"
  api_key_file = "/etc/patchbreech/setup.key"
  setup_file   = "${path.module}/fleet.json"
}
```

- **Everything goes by its name**, never by an ID: a job names its tags, its
  devices and its scripts. So a name that two scripts, two jobs or two
  devices share is refused where it would have to say which.
- **A section that is not in the document is left alone.** Within one that is,
  what the document does not name stays too, unless `prune` is asked for. A
  setting is never deleted: put its default in the file.
- **All of it is looked over before anything is changed**, and everything that
  is wrong is said at once. A field that is misspelled is refused. Applying
  the same document again changes nothing.
- **Each section also needs what its page needs**: `roles` needs `accounts`,
  `tags` needs `tags`, `scripts` needs `script-editing` and `scripts`,
  `software_rules` needs `inventory`, `held` needs `devices`, `package_checks`
  and `vendor_releases` need `scripts`, and `jobs` needs `jobs` and what each
  job does to its devices, such as `install`.
- **A change that is refused while the document is applied** (a role that holds
  more than one's own, a tag that a hold still names) stops it there. The
  answer is 409 and says how many changes were made before it; applying the
  document again goes on from there.
- **What is not in it:** accounts, API keys, reports and sign-in providers,
  which are a person's own or name a secret; which devices carry a tag that is
  put on by hand; a job that runs once; and every secret.
- A package check that is added or changed runs on its devices at once, as it
  does when it is made on its page. A script whose text is changed runs with
  the new text from its next run on.

## From the command line

`patchbreech api` asks the API from a terminal or a script. There is a
command for each request above, named as the tools of `patchbreech mcp` are:

```sh
export PATCHBREECH_PORTAL=https://portal.example
export PATCHBREECH_API_KEY_FILE=/etc/patchbreech/script.key
patchbreech api list-devices --all
patchbreech api list-patches --name openssl --devices count
patchbreech api install-updates --id 3f2a9c417b05 --updates security --only routine
patchbreech api get-job --id 7c1d02e86a3f
```

| Command | The request it makes |
|---|---|
| `patchbreech api key-info` | `GET /api/v2` |
| `patchbreech api overview` | `GET /api/v2/overview` |
| `patchbreech api metrics` | `GET /api/v2/metrics` |
| `patchbreech api daily-numbers` | `GET /api/v2/numbers` |
| `patchbreech api list-devices` | `GET /api/v2/devices` |
| `patchbreech api get-device` | `GET /api/v2/devices/{id}` |
| `patchbreech api device-software` | `GET /api/v2/devices/{id}/software` |
| `patchbreech api search-software` | `GET /api/v2/software` |
| `patchbreech api list-containers` | `GET /api/v2/containers` |
| `patchbreech api device-containers` | `GET /api/v2/devices/{id}/containers` |
| `patchbreech api list-vulnerabilities` | `GET /api/v2/vulnerabilities` |
| `patchbreech api list-patches` | `GET /api/v2/patches` |
| `patchbreech api patching-times` | `GET /api/v2/patching-times` |
| `patchbreech api list-not-covered` | `GET /api/v2/not-covered` |
| `patchbreech api list-jobs` | `GET /api/v2/jobs` |
| `patchbreech api list-policies` | `GET /api/v2/policies` |
| `patchbreech api get-job` | `GET /api/v2/jobs/{id}` |
| `patchbreech api list-tags` | `GET /api/v2/tags` |
| `patchbreech api list-activity` | `GET /api/v2/activity` |
| `patchbreech api list-scripts` | `GET /api/v2/scripts` |
| `patchbreech api get-script` | `GET /api/v2/scripts/{id}` |
| `patchbreech api list-held` | `GET /api/v2/held` |
| `patchbreech api list-software-rules` | `GET /api/v2/software-rules` |
| `patchbreech api list-package-checks` | `GET /api/v2/package-checks` |
| `patchbreech api list-vendor-releases` | `GET /api/v2/vendor-releases` |
| `patchbreech api list-settings` | `GET /api/v2/settings` |
| `patchbreech api export-setup` | `GET /api/v2/setup` |
| `patchbreech api read-log` | `GET /api/v2/logs` |
| `patchbreech api list-reports` | `GET /api/v2/reports` |
| `patchbreech api list-accounts` | `GET /api/v2/accounts` |
| `patchbreech api list-roles` | `GET /api/v2/roles` |
| `patchbreech api list-sign-in-providers` | `GET /api/v2/sign-in-providers` |
| `patchbreech api get-account-provisioning` | `GET /api/v2/sign-in-providers/{id}/accounts` |
| `patchbreech api list-webhooks` | `GET /api/v2/webhooks` |
| `patchbreech api list-enrollment-tokens` | `GET /api/v2/enrollment-tokens` |
| `patchbreech api openapi` | `GET /api/v2/openapi.json` |
| `patchbreech api check-device` | `POST /api/v2/devices/{id}/check` |
| `patchbreech api install-updates` | `POST /api/v2/devices/{id}/install` |
| `patchbreech api restart-device` | `POST /api/v2/devices/{id}/restart` |
| `patchbreech api create-job` | `POST /api/v2/jobs` |
| `patchbreech api set-group-roles` | `PUT /api/v2/sign-in-providers/{id}/group-roles` |
| `patchbreech api apply-device-list` | `POST /api/v2/tags/from-file` |
| `patchbreech api list-expected-devices` | `GET /api/v2/expected-devices` |
| `patchbreech api forget-expected-device` | `DELETE /api/v2/expected-devices/{name}` |
| `patchbreech api list-goals` | `GET /api/v2/goals` |
| `patchbreech api create-goal` | `POST /api/v2/goals` |
| `patchbreech api delete-goal` | `DELETE /api/v2/goals/{id}` |
| `patchbreech api job-action` | `POST /api/v2/jobs/{id}/{action}` |
| `patchbreech api set-job-people` | `PUT /api/v2/jobs/{id}/people` |
| `patchbreech api cancel-run` | `POST /api/v2/runs/{id}/cancel` |
| `patchbreech api create-tag` | `POST /api/v2/tags` |
| `patchbreech api plan-tag` | `PUT /api/v2/tags/{name}` |
| `patchbreech api delete-tag` | `DELETE /api/v2/tags/{name}` |
| `patchbreech api set-device-tags` | `PUT /api/v2/devices/{id}/tags` |
| `patchbreech api tag-devices` | `POST /api/v2/tags/{name}/devices` |
| `patchbreech api end-device` | `POST /api/v2/devices/{id}/end` |
| `patchbreech api create-enrollment-token` | `POST /api/v2/enrollment-tokens` |
| `patchbreech api withdraw-enrollment-token` | `DELETE /api/v2/enrollment-tokens/{id}` |
| `patchbreech api create-script` | `POST /api/v2/scripts` |
| `patchbreech api update-script` | `PUT /api/v2/scripts/{id}` |
| `patchbreech api delete-script` | `DELETE /api/v2/scripts/{id}` |
| `patchbreech api hold-updates` | `POST /api/v2/held` |
| `patchbreech api change-hold` | `PUT /api/v2/held/{id}` |
| `patchbreech api release-hold` | `DELETE /api/v2/held/{id}` |
| `patchbreech api create-software-rule` | `POST /api/v2/software-rules` |
| `patchbreech api delete-software-rule` | `DELETE /api/v2/software-rules/{id}` |
| `patchbreech api create-package-check` | `POST /api/v2/package-checks` |
| `patchbreech api delete-package-check` | `DELETE /api/v2/package-checks/{id}` |
| `patchbreech api run-package-check` | `POST /api/v2/package-checks/{id}/run` |
| `patchbreech api create-vendor-release` | `POST /api/v2/vendor-releases` |
| `patchbreech api update-vendor-release` | `PUT /api/v2/vendor-releases/{id}` |
| `patchbreech api delete-vendor-release` | `DELETE /api/v2/vendor-releases/{id}` |
| `patchbreech api change-setting` | `PUT /api/v2/settings/{key}` |
| `patchbreech api apply-setup` | `PUT /api/v2/setup` |
| `patchbreech api reset-settings` | `POST /api/v2/settings/reset` |
| `patchbreech api send-test-mail` | `POST /api/v2/settings/mail-test` |
| `patchbreech api create-report` | `POST /api/v2/reports` |
| `patchbreech api report-action` | `POST /api/v2/reports/{id}/{action}` |
| `patchbreech api delete-report` | `DELETE /api/v2/reports/{id}` |
| `patchbreech api create-account` | `POST /api/v2/accounts` |
| `patchbreech api change-account` | `POST /api/v2/accounts/{name}/{change}` |
| `patchbreech api sign-out-everybody` | `POST /api/v2/accounts/sign-out` |
| `patchbreech api set-account-password` | `PUT /api/v2/accounts/{name}/password` |
| `patchbreech api delete-account` | `DELETE /api/v2/accounts/{name}` |
| `patchbreech api create-role` | `POST /api/v2/roles` |
| `patchbreech api update-role` | `PUT /api/v2/roles/{name}` |
| `patchbreech api delete-role` | `DELETE /api/v2/roles/{name}` |
| `patchbreech api create-sign-in-provider` | `POST /api/v2/sign-in-providers` |
| `patchbreech api update-sign-in-provider` | `PUT /api/v2/sign-in-providers/{id}` |
| `patchbreech api delete-sign-in-provider` | `DELETE /api/v2/sign-in-providers/{id}` |
| `patchbreech api set-account-provisioning` | `PUT /api/v2/sign-in-providers/{id}/accounts` |
| `patchbreech api stop-account-provisioning` | `DELETE /api/v2/sign-in-providers/{id}/accounts` |
| `patchbreech api create-webhook` | `POST /api/v2/webhooks` |
| `patchbreech api change-webhook` | `PUT /api/v2/webhooks/{id}` |
| `patchbreech api test-webhook` | `POST /api/v2/webhooks/{id}/test` |
| `patchbreech api delete-webhook` | `DELETE /api/v2/webhooks/{id}` |

The Tab key finishes the commands and their options once your shell was told:
`patchbreech completion --help` has the line for bash, zsh, fish and PowerShell.

`patchbreech api help` prints the list, and a command with `--help` says what
it does and lists its options. What a request takes is an option of its
command: `--id`, `--name`, `--limit`, and for a job `--title`, `--tags web,db`,
`--window-minutes 90`. A list of names takes commas or is given again; exact
updates are given one at a time as their kind and name, `--items "apt|openssl"`.

- The answer is printed as the portal gave it, as JSON on standard output.
  A list is printed a page at a time with `total`, the size of the whole
  list, and `next_after`, which `--after` takes for the next page. `--all`
  fetches every page and prints one list.
- `--portal` and `--api-key-file` say which portal and which key, or
  `PATCHBREECH_PORTAL` and `PATCHBREECH_API_KEY_FILE` in the environment;
  `--ca` names a certificate authority of the portal's own. The key is read
  from a file (`-` is standard input) and is never an option, where other
  users of the machine could read it. A redirect is not followed, so the key
  goes to the address given and nowhere else.
- It ends with 0 when the portal did what was asked, with 1 when the portal
  could not be asked or refused, whose words are printed, and with 2 when the
  command was not typed as it has to be; nothing is sent then.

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

## More settings of a job

`POST /api/v2/jobs` and the jobs in the setup file also take: `step_first`,
`step_share` (percent) and `step_wait` (minutes) with `"rollout": "canary"`;
`after_job` (the earlier job's ID; in the setup file its title) with
`after_percent`; `take_until` (such as `2026-10-08T03:00:00Z`); `spread`;
`ahead_hours`; `warn_minutes` with `defers`; and `max_changes`. What each does
is in [PORTAL.md](PORTAL.md#how-a-job-goes-about-its-devices).
