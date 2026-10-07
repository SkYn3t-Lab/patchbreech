<p align="center"><img src="assets/banner.png" alt="patchbreech" width="100%"></p>

# patchbreech

One place to keep everything up to date. A portal shows every device you
own and what is pending on it; an agent on each machine scans everything
that machine runs and patches it; and devices that cannot run an agent,
such as routers and appliances, are scanned and patched by an agent that
can reach them.

Every kind of update is handled the same way: find what has a newer
version, apply it under the policy you set, check the result, and put the
old version back if the new one is bad.

`docs/ARCHITECTURE.md` describes the design and `docs/FEATURES.md` lists
what is done and what is planned.

**Status: early.** Version 0.19.0 has the portal, agents that report to it
and take work from it, agentless devices that an agent looks after over
SSH, a gateway for machines with no direct way out, and thirteen update
types: Docker containers; packages on Debian and Ubuntu (apt), Fedora and
Red Hat Enterprise Linux (dnf), openSUSE (zypper), Arch (pacman), Alpine
(apk), OpenWrt (opkg) and FreeBSD (pkg, and freebsd-update for the base
system of releases before 15), with the relatives of each; snaps and
flatpaks;
Windows Update; and Windows applications through winget. From the portal you can check a
device for updates, install what you choose, run saved scripts, restart a
device, and set jobs to do any of that on a schedule for the devices and
tags you pick. The other update types and operating systems are being
built.

## What the container updater does today

- Asks the registry for the digest a tag points at and pulls only when it
  has changed.
- Recreates the container from the new image with the same settings:
  environment, mounts, networks and fixed addresses, limits, restart policy,
  labels. Anonymous volumes are carried over with their data.
- Keeps the old container, renamed, until the new one has proved itself:
  healthy by its own health check, or still up after a settle time when it
  has none. If the new one cannot be created or started, fails its health
  check, exits or restart-loops, the old one is put back and started again.
- Updates Compose services after the services they depend on, and restarts
  a dependent whose `depends_on` entry says `restart: true`.
- Says so plainly when it cannot update something: an image pinned by
  digest, an image built on the host, a container started from an image ID.
- Has no third-party dependencies. It speaks to the Docker engine and to
  registries with the Go standard library alone, and negotiates the engine
  API version itself.

## The portal and its agents

```sh
# On the machine that will hold the portal:
./patchbreech portal --listen 127.0.0.1:8480 --data /var/lib/patchbreech-portal
```

On first start the portal writes an administrator token to the file
`admin-token` in its data directory. Sign in with it, choose *Add a device*,
and run the command it shows on each machine:

```sh
patchbreech agent --portal https://portal.example --enrol <one-time token>
```

The agent scans the machine, reports what is pending, and repeats every hour
(`--interval`). The portal lists every device, when it last reported, what
is pending on it, how much of that is security fixes, and whether it needs
a restart. It shows a device as not reporting once two scans are missed.

### What you can do from the portal

- **On a device's page:** check for updates now; tick updates and install
  them; install only the security fixes, or everything; run a saved script;
  restart the device; put manual tags on it; see the work it has done.
- **Jobs:** a job is a title, the devices and tags it applies to (with tags
  to leave out), up to five actions before, the updates to install, up to
  five actions after, and when. Updates are chosen as security fixes only,
  everything, or names matching a pattern, of every kind or of chosen
  kinds. A job runs now, once at a set time, or on a schedule; it can be
  disabled, started by hand, copied and deleted. Each run records, per
  device, what every step did, each update installed with its old and new
  version, and the output of each script.
- **Windows:** a job has a window. A device that has not started the work
  inside it does not start at all.
- **Failure handling:** stop at the first failed step or carry on; retry
  failed updates a set number of times. An update counts as installed only
  if a fresh scan no longer lists it, whatever the installer said.
- **Roll-out:** a job reaches its devices all at once, one first and then
  the rest, or one at a time, in order of name. The next devices get their
  turn only when the ones before finished cleanly; otherwise the roll-out
  stops and the devices still waiting are skipped.
- **Restarts:** never, only if an update requires it, or always.
- **Scripts:** a library of saved scripts, for sh or PowerShell. Exit status
  0 is success, 12 cancels the rest of the job on that device, anything
  else is a failure.
- **Tags:** manual tags you put on devices, and dynamic tags with a rule
  (operating system, processor, name pattern, kind of update, has a
  security fix pending, has anything pending, needs a restart, has nothing
  pending). A new portal starts with a set of dynamic tags. Tags are worked
  out again at each run, so a recurring job follows devices as they change.
- **Patches:** every pending update across all devices and who needs it.
- **Activity:** every change an operator made, every job started and every
  result returned.

Two things a device does only if its own agent was started to allow them,
whatever the portal asks: running scripts (`--allow-scripts`) and restarting
(`--allow-reboot`). An agent that is not running as administrator cannot
install system packages and says so.

| Portal flag | Variable | Meaning |
|---|---|---|
| `--listen` | `LISTEN` | Address to listen on. Default `127.0.0.1:8480`, this machine only. |
| `--data` | `DATA` | Directory for the portal's state. |
| `--tls-cert`, `--tls-key` | `TLS_CERT`, `TLS_KEY` | Serve HTTPS directly with this certificate. |
| `--behind-proxy` | `BEHIND_PROXY` | A reverse proxy in front terminates TLS. |

| Agent flag | Variable | Meaning |
|---|---|---|
| `--portal` | `PORTAL` | Address of the portal. Must be `https` unless it is this same machine. |
| `--enrol` | `ENROL_TOKEN` | One-time token, needed the first time only. |
| `--state` | `STATE` | File that holds the device's identity. |
| `--interval` | `INTERVAL` | Seconds between scans. Default 3600. |
| `--ca` | `CA` | Extra certificate authority to trust for the portal. |
| `--poll` | `POLL` | Seconds between asking the portal for work. Default 30. |
| `--targets` | `TARGETS` | File listing devices without an agent that this agent looks after. |
| `--proxy` | `PROXY` | Gateway to reach the portal and package repositories through. |
| `--allow-scripts` | `ALLOW_SCRIPTS` | Let the portal run its saved scripts on this device. |
| `--allow-reboot` | `ALLOW_REBOOT` | Let the portal restart this device. |
| `--once` | | Scan, report, do any waiting work once, then exit. |

What keeps this safe: agents connect outward and listen on nothing; every
secret is stored by the portal only as a hash; a report carries names and
versions, never settings; work is sent as one of five fixed kinds of step;
scripts and restarts need the device's own consent; and the portal's pages
load nothing from any other site and run no script of their own.

### Accounts and roles

The administrator token signs in as an admin and is how the first accounts
are made, under **Accounts**. After that each person signs in with their
own name and password, and the activity log records what each one did.

| Role | May |
|---|---|
| viewer | Read everything. |
| operator | Also send work to devices: check, install, run a saved script, restart, and make jobs and tags. |
| admin | Also write and delete scripts, add devices and end their access, and manage accounts. |

Writing scripts is for admins because a script runs as root on any device
that allows scripts; an operator can run the ones an admin has saved. The
role is checked on every request, so a change of role, or turning an
account off, takes effect at once and signs the account out. Nobody can
take away the rights of the account they are signed in with. Passwords
are at least 12 characters and are stored only as a salted PBKDF2
(HMAC-SHA256, 600,000 rounds) hash. Each account can add a second factor
under **Your account**: a six-digit time-based code from any authenticator
app, asked for with the password at sign-in. A code is accepted once. An
admin can turn an account's second factor off if its phone is lost. Keep the administrator token
somewhere safe for the day no account can sign in.

### Devices that cannot run an agent

A router, a switch or an appliance is looked after by an agent on another
machine, which signs in to it over SSH the way an administrator would. Give
that agent a targets file:

```json
[
  {"name": "edge-router", "ssh": "root@192.0.2.1", "key": "/etc/patchbreech/router.key"},
  {"name": "backup-box", "ssh": "admin@192.0.2.20", "sudo": true, "allow_reboot": true}
]
```

```sh
patchbreech agent --targets /etc/patchbreech/targets.json
```

Each target appears in the portal as a device of its own, marked with the
agent that looks after it, with its own pending updates, tags, jobs and
history. Checking, installing and running scripts work on it as they do on
any device; the work is handed to the agent, which carries it out on the
target. Targets are scanned for apt and opkg packages.

| Field | Meaning |
|---|---|
| `name` | What the portal calls the device. |
| `ssh` | Where to sign in, as `user@host`. |
| `port` | SSH port, if not 22. |
| `key` | Private key file. Without it, the account's default key. |
| `sudo` | Run commands through `sudo -n`, for a login that is not root. |
| `allow_reboot` | Let the portal restart this device. The agent must also have been started with `--allow-reboot`. |

The login stays in that file on that agent. The portal is never told how a
target is reached, and a target has no secret of its own: it cannot speak
to the portal, only be spoken for by its agent.

### Machines with no direct way out

A gateway is a proxy that such machines reach the portal and their package
repositories through. It also keeps every package file it fetches over
plain HTTP, so a hundred machines installing the same update download it
once.

```sh
# On a machine that can reach both the internet and the others:
patchbreech gateway --listen 0.0.0.0:8481 --cache /var/cache/patchbreech \
  --clients 192.0.2.0/24 --portal https://portal.example

# On each machine behind it:
patchbreech agent --portal https://portal.example --proxy http://gateway.example:8481
```

| Gateway flag | Variable | Meaning |
|---|---|---|
| `--listen` | `LISTEN` | Address to listen on. Default `127.0.0.1:8481`, this machine only. |
| `--cache` | `CACHE` | Directory for kept package files. |
| `--cache-size` | `CACHE_SIZE` | Most the cache may hold, in gigabytes. Default 20. The least recently used files go first. |
| `--clients` | `CLIENTS` | Networks whose machines may use the gateway. Default: this machine and the private ranges. |
| `--allow` | `ALLOW` | Destination domains to allow, separated by commas. Empty allows any public destination. |
| `--portal` | `PORTAL` | Address of the portal, the one private address the gateway will connect to. |

`GET /status` on the gateway's own address returns its counts as JSON:
requests served from the cache, files fetched and kept, bytes saved,
tunnels, refusals and the size of the cache.

What it does and does not do:

- **Kept:** package files fetched over plain HTTP (`.deb`, `.rpm`, `.apk`,
  `.ipk`, `.msu`, `.cab`, `.msi` and their relatives). A published package
  never changes, and the package manager checks each one against a signed
  index, so a kept copy cannot be passed off as something else.
- **Never kept:** indexes and release files, which change under the same
  name, and anything fetched through an HTTPS tunnel, which the gateway
  carries untouched and cannot read.
- **Repositories that are HTTPS only:** give the machine the repository's
  address on the gateway instead, `http://gateway.example:8481/mirror/`
  followed by the repository's host and path. The gateway fetches it over
  HTTPS itself, checking the certificate, and keeps the package files. For
  apt that is a line such as
  `deb http://gateway.example:8481/mirror/download.example.org/linux/debian stable main`.
  The machine still checks every package against the repository's signed
  index, so the gateway is not trusted for what the packages contain. A
  request that carries a login is passed on and never kept.
- **Refused:** private, loopback and link-local destinations, so the
  gateway is no way into the network it sits on; tunnels to any port but
  443; and any client outside `--clients`. A name is checked against the
  very address that is then connected to.
- **The portal behind a shared proxy:** the portal's address is the one
  private destination allowed, and a reverse proxy may serve other sites
  from it. So a tunnel to that address is carried only if the connection's
  first message asks for the portal by name; any other site, and anything
  that is not an encrypted connection, is cut off.
- **Uses it today:** the agent's own traffic to the portal, its registry
  checks, and apt. Container images are pulled by the engine, and Windows
  Update and winget use the system's own proxy setting, so point those at
  the gateway separately. Agentless devices fetch from wherever they
  already do.

## Seeing what is pending

```sh
go build -o patchbreech ./cmd/patchbreech
./patchbreech scan
```

```
TYPE       NAME          CURRENT                 AVAILABLE               NOTE
container  web           nginx:alpine (5e1bcd7)  a3f9c21d04be
apt        libfreetype6  2.13.2+dfsg-1ubuntu0.1  2.13.2+dfsg-1ubuntu0.2  security
apt        unbound       1.19.2-1ubuntu3.9       1.19.2-1ubuntu3.10      security

3 pending on host1; checked: [container apt]
```

`scan` asks every update type present on the machine and changes nothing.
`--json` prints the same report in the form an agent sends to the portal.
Four update types exist so far: Docker containers; packages on Debian,
Ubuntu and their relatives; Windows Update; and Windows applications
through winget.

On Windows, run the agent as SYSTEM from a start-up task: Windows Update
refuses to download or install for a remote sign-in, and the agent needs
to come back after a restart.

## Running the container updater

```sh

# See what would change, and change nothing:
./patchbreech --run-once --monitor-only

# Prove that every container would be rebuilt faithfully. For each one it
# creates the replacement, never starts it, compares the two and removes it:
./patchbreech --preflight

# Check every night at 05:00 and remove superseded images:
./patchbreech --schedule "0 0 5 * * *" --cleanup
```

It needs access to the Docker socket (`/var/run/docker.sock`, or
`DOCKER_HOST=unix:///path`).

As a container:

```sh
docker build -t patchbreech .
docker run -d --name patchbreech \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -e TZ=America/New_York \
  patchbreech --schedule "0 0 5 * * *" --cleanup
```

The image holds the binary and a certificate bundle and nothing else. Its
health check runs `patchbreech --health-check`, which fails when the
scheduler has stopped showing signs of life or a run that was due has not
started, so a process that is up but no longer scheduling is reported as
unhealthy.

## Settings

Every flag can also be given as an environment variable named
`PATCHBREECH_<NAME>`.

| Flag | Variable | Meaning |
|---|---|---|
| `--run-once` | `RUN_ONCE` | Check once and exit. The exit status is 1 if any update failed. |
| `--schedule` | `SCHEDULE` | Six-field cron expression: second minute hour day month weekday. |
| `--interval` | `POLL_INTERVAL` | Seconds between checks when no schedule is set. Default 86400. |
| `--cleanup` | `CLEANUP` | Remove the old image after a successful update. |
| `--monitor-only` | `MONITOR_ONLY` | Report available updates without applying them. |
| `--no-pull` | `NO_PULL` | Never contact a registry; act only on images already on the host. |
| `--label-enable` | `LABEL_ENABLE` | Only touch containers labelled `enable=true`. |
| `--scope` | `SCOPE` | Only touch containers labelled with this scope. |
| `--include-stopped` | `INCLUDE_STOPPED` | Also update created and exited containers. |
| `--include-restarting` | `INCLUDE_RESTARTING` | Also update restarting containers. |
| `--stop-timeout` | `TIMEOUT` | Seconds to wait for a container to stop. Default 10. |
| `--preflight` | | Build, compare and discard the replacement of every selected container without starting it. Prints the names of any settings that would differ, never their values. Exit status 1 if any differ. |
| `--health-check` | | Exit 0 if a running patchbreech's scheduler is alive, 1 if not. |
| `--settle` | `SETTLE` | Seconds a new container without a health check must stay up before the old one is discarded. Default 10. |
| `--health-timeout` | `HEALTH_TIMEOUT` | Longest wait, in seconds, for a new container's health check. Default 300. |
| `--host` | `DOCKER_HOST` | Path of the Docker engine socket. |

Names given after the flags limit the run to those containers.

## Labels

Each label is named `patchbreech.<name>`.

| Label | Meaning |
|---|---|
| `enable=false` | Never touch this container. |
| `enable=true` | Touch this container when `--label-enable` is set. |
| `monitor-only=true` | Report an available update for this container but do not apply it. |
| `scope=<name>` | This container belongs to the instance started with `--scope <name>`, and to no other. |

## Output

One line per event, and one summary line per run:

```
time="2026-10-06T23:53:27-04:00" level=info msg="Session done" Failed=0 Scanned=1 Updated=1 Available=0 Skipped=0
```

`Available` counts monitor-only containers with an update waiting.
`Skipped` counts containers that cannot be updated, each with its reason on
a line of its own.

## Tests

```sh
go vet ./... && go test ./...

# Updates and rollbacks against throwaway containers on a real engine:
go build -o /tmp/patchbreech ./cmd/patchbreech && sh tests/live.sh /tmp/patchbreech

# The scheduler health check against live, stale and missing heartbeats:
sh tests/health.sh /tmp/patchbreech

# The portal and an agent end to end, on a loopback port:
sh tests/portal.sh /tmp/patchbreech

# Jobs from the portal carried out by an agent on a throwaway old machine:
sh tests/control.sh /tmp/patchbreech

# An agent looking after another test machine over SSH (upgrades one package there):
sh tests/agentless.sh /tmp/patchbreech user@test-machine /path/to/key

# Accounts and roles: what each role may and may not do:
sh tests/accounts.sh /tmp/patchbreech

# The gateway: caching, refusals and an agent reaching a portal through it:
sh tests/gateway.sh /tmp/patchbreech

# Each Linux family: a real update installed on a throwaway old machine.
# Needs a statically linked binary (CGO_ENABLED=0 go build ...):
sh tests/families.sh /tmp/patchbreech
```

## Where things are

| Path | What it holds |
|---|---|
| `cmd/patchbreech/` | The program: one package, one binary. |
| `cmd/patchbreech/main.go` | The subcommands, settings and logging, and the standalone updater's schedule. |
| `cmd/patchbreech/update*.go` | Finding and applying updates. `update.go` is the common part; there is one file for each update type (`update_apt.go`, `update_dnf.go`, and so on), and `update_containers*.go` holds the container updater with its engine and registry clients. |
| `cmd/patchbreech/scan.go` | The report of what is pending on a machine. |
| `cmd/patchbreech/agent*.go` | The agent: talking to the portal, carrying out work, and looking after devices that cannot run one. |
| `cmd/patchbreech/portal*.go`, `cmd/patchbreech/web/` | The portal: its state and API, jobs and tags, and its pages, templates and stylesheet. |
| `cmd/patchbreech/gateway.go` | The gateway. |
| `cmd/patchbreech/cron.go` | Schedules. |
| `docs/` | The design and the list of what is done and planned. |
| `tests/` | End-to-end tests, each a shell script that takes the built binary. |
| `tools/` | Scripts that make the images in `assets/` and the portal's screenshots. |
| `assets/` | The banner and icon. |

## License

patchbreech is free software under the MIT License (`LICENSE`).
