# Architecture

One program, four roles. The same binary is the portal, the agent, the
gateway, and a standalone updater for a single machine.

```
                        +---------------------------+
   browser  --------->  |          portal           |   one place to see and
                        |  web interface and API    |   decide everything
                        |  devices, pending updates,|
                        |  policy, approvals, history|
                        +-------------^-------------+
                                      |  agents connect outward (HTTPS);
                                      |  the portal never connects to them
            +-------------------------+--------------------------+
            |                         |                          |
     +------+------+           +------+------+            +------+------+
     |    agent    |           |    agent    |            |    agent    |
     |  Linux host |           | Windows host|            |  any host   |
     +------+------+           +-------------+            +------+------+
            | scans and patches itself                           |
            |                                                    | agentless:
     containers, packages, ...                                   | SSH or the
                                                                 | device's own
                                                          +------v------+
                                                          | router,     |
                                                          | switch, NAS,|
                                                          | appliance   |
                                                          +-------------+
```

## Roles

**Portal.** A web interface and an API over one PostgreSQL database. It holds the
list of devices, what each has pending, the policy for each, and the history
of what was done. It decides; it never touches a device itself.

**Agent.** Runs on every machine that can run one, on any operating system.
It scans everything on that machine, reports what it finds, and applies what
the policy or an operator has approved. It also scans and patches devices
that cannot run an agent, reaching them the way an administrator would.

**Gateway.** A proxy for machines with no direct way out. Agents behind it
reach the portal and their package repositories through it, and it keeps
the package files it fetches so each is downloaded once. It is also a
mirror for container registries: an engine pointed at it gets each layer
of an image from the gateway after the first machine has pulled it, every
layer checked against the digest it is named by. It holds no
secret and decides nothing: it cannot read an encrypted connection it
carries, and it will not connect to a private address other than the
portal's.

**Standalone.** `patchbreech run` does the same work on one machine with no
portal: a schedule, local settings, a log line per run.

## Providers

Every kind of update is a provider: container images, apt packages, Windows
Update, and so on. A provider answers three questions.

| Question | Meaning |
|---|---|
| Present? | Does this target have the thing at all (a Docker engine, apt, winget)? |
| Scan | What is installed, what newer version exists, and can it be applied? |
| Apply | Install the named updates, verify, and undo if the result is bad. |

A provider runs its commands through an **executor**. The local executor
runs them on the machine the agent is on. A remote executor runs the same
commands on another device, so most providers work agentlessly with no code
of their own. A provider for devices with nothing but a management
interface is planned, and none exists yet.

Adding an update type means adding one provider. Nothing else changes: the
portal shows whatever providers report.

## Devices

A device is anything that receives updates: a server, a workstation, a
router. Each appears once in the portal, whether an agent runs on it or an
agent elsewhere scans it. An agentless device is listed under the agent that
reaches it, with its own pending updates, policy and history.

## Policy

Nothing is installed unless a job says so. A job names what to do, on
which devices (by name or by tag), and when: now, once at a set time, or on
a schedule. A policy is a job that stands: on its schedule it installs what
it allows (the security fixes or everything, only the routine updates, only
after an update has been out for some days, never what it names), and waits
for a person's approval first if it was told to.

Rules that hold whatever the job: a device is never restarted unless the
job says so and the device's own agent was started to allow it; a job goes
to its devices all at once, one at a time, or to one first and the rest
only if that one finishes cleanly, as the job says; and an update counts as
installed only when a scan afterward no longer finds it.

How a run goes is worked out on the portal (`internal/portal/steps.go`):
the turns of a roll-out and the wait between them, a job that follows
another, devices that join later, and each device's own start time. A run
that must wait is queued with the time it may start. The countdown before a
restart (`internal/updates/warn.go`), downloading ahead
(`internal/updates/download.go`) and the machine's own commands
(`internal/agent/commands.go`) are the agent's.

## Security

An agent runs with enough privilege to patch its machine, so the channel
that tells it what to do is the most sensitive part of the design.

- **Agents connect outward.** No agent listens on the network. A machine
  that runs an agent gains no open port.
- **Typed actions only.** Work is sent as one of a few fixed kinds of step:
  scan, refresh, install updates, restart, run a saved script, and install,
  uninstall or roll back named software. Restarting, scripts and named
  software happen only on a device whose own agent was started with
  permission for them, which the portal cannot grant, so control of the portal is not a
  remote shell on a device that has not agreed to be one.
- **Enrollment.** An agent joins with a token, good for one machine unless
  it was made for many, and receives its own
  secret, which the portal stores only as a hash. Revoking a device ends
  its access without touching any other.
- **Least privilege for agentless targets.** An agent reaches a device with
  credentials that live on that agent alone. The portal never holds them.
- **Names from outside stay names.** A package name or version that begins
  with a dash, or holds a line's end or another character that cannot be
  seen, is held back with the reason shown and given to no tool.
- **Signed updates.** An agent takes a new version of itself only when its
  makers signed it, with ML-DSA-65 and Ed25519. The portal passes the
  signature on and cannot make one.
- **Nothing secret in reports.** Scans report names and versions. Settings
  that can carry credentials, such as container environments, never leave
  the device.
- **TLS** between agents and portal, and between browser and portal. Every
  connection this program opens offers the post-quantum key exchange
  X25519MLKEM768, and uses it when the other side has it too. Certificates,
  and the signatures of a company's sign-in service, are the other side's
  and are not post-quantum today. A gateway joins the two ends of such a
  connection and reads only the name of the site in its first message, so
  the key exchange is the one the agent and the portal agree on.
- **SSH, for devices with no agent,** is the machine's own `ssh`, and
  patchbreech sets no key exchange for it. OpenSSH uses a hybrid
  post-quantum exchange by default since 9.0 (`sntrup761x25519-sha512`,
  and `mlkem768x25519-sha256` since 10.0), so two machines of that age
  have one between them; an older far machine brings the connection down
  to what it offers.

## Storage

The portal keeps its state in one PostgreSQL database, reached with a
client of its own on the standard library, so the program still has no
dependency to fetch. One portal writes to a database at a time: the writer
is a row confirmed in every transaction, and a portal that was replaced
stops instead of writing over its successor. The portal also holds every
device in memory, which is what its lists of devices answer from, but not
a device's list of pending updates: that is in the database alone, with
the counts a page about many devices needs of it kept beside the device,
and a count for each update across the fleet kept by the database itself.
A page that needs a list reads it. Measured with made-up fleets, each
device with 300 updates pending, on 0.48.0, a portal held 44 MB with
2,000 devices and 77 MB with 5,000 once they were loaded, where it held
578 MB and 1,383 MB while it kept the lists: 0.022 and 0.015 MB a device
where it was 0.29 and 0.28. Measured on 0.71.0 with 10,000 devices it
held 139 MB once they were loaded, 0.014 MB a device, and 229 MB after
every page, spreadsheet and API answer had been read. What is left of a
device in memory is its asset and what is inside its containers. A portal that runs under a memory limit of
its own, a container's or a service's (`MemoryMax=`), reads it as it
starts and tells Go, which then collects what is no longer used before
the limit instead of letting memory grow to about twice what is held
while large answers are being made. Setting
`GOMEMLIMIT` yourself is heeded in its place. Log files stay files, in
the data folder.

## What exists today

The portal, the agent, the gateway, the standalone role and agentless
devices over SSH,
with providers for containers, apt, dnf, yum, zypper, pacman, apk, opkg, pkg,
freebsd-update, snap, flatpak, Windows Update and winget, for the machine and
for each person who uses it. See
`FEATURES.md` for the state of everything else.
