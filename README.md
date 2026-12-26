<p align="center">
  <img src="assets/banner.png" alt="patchbreech: an old gray fox in spectacles and a patched coat, mending things at a workbench by lamplight, a bobbin in one paw and a threaded needle in the other" width="100%">
</p>

<p align="center">
  <b>Every update on every machine, from one page.</b><br>
  The aim: every operating system and every kind of update. A portal, an agent for each machine, a way in for the ones that cannot run an agent. One binary with no third-party code; the portal needs a PostgreSQL database, and nothing else needs anything.
</p>

<p align="center">
  <img alt="Written in Go" src="https://img.shields.io/badge/written%20in-Go-00ADD8">
  <img alt="Third-party code: none" src="https://img.shields.io/badge/third--party%20code-none-2ea44f">
  <img alt="The portal needs PostgreSQL" src="https://img.shields.io/badge/portal%20needs-PostgreSQL-336791">
  <img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue">
</p>

<p align="center">
  <img alt="Tested on Ubuntu" src="https://img.shields.io/badge/Ubuntu-2ea44f">
  <img alt="Tested on Debian" src="https://img.shields.io/badge/Debian-2ea44f">
  <img alt="Tested on Proxmox VE" src="https://img.shields.io/badge/Proxmox%20VE-2ea44f">
  <img alt="Tested on Red Hat Enterprise Linux" src="https://img.shields.io/badge/Red%20Hat%20Enterprise%20Linux-2ea44f">
  <img alt="Tested on CentOS Stream" src="https://img.shields.io/badge/CentOS%20Stream-2ea44f">
  <img alt="Tested on Rocky Linux" src="https://img.shields.io/badge/Rocky%20Linux-2ea44f">
  <img alt="Tested on AlmaLinux" src="https://img.shields.io/badge/AlmaLinux-2ea44f">
  <img alt="Tested on Oracle Linux" src="https://img.shields.io/badge/Oracle%20Linux-2ea44f">
  <img alt="Tested on Amazon Linux" src="https://img.shields.io/badge/Amazon%20Linux-2ea44f">
  <img alt="Tested on Fedora" src="https://img.shields.io/badge/Fedora-2ea44f">
  <img alt="Tested on Mageia" src="https://img.shields.io/badge/Mageia-2ea44f">
  <img alt="Tested on SUSE Linux Enterprise" src="https://img.shields.io/badge/SUSE%20Linux%20Enterprise-2ea44f">
  <img alt="Tested on openSUSE" src="https://img.shields.io/badge/openSUSE-2ea44f">
  <img alt="Tested on Arch Linux" src="https://img.shields.io/badge/Arch%20Linux-2ea44f">
  <img alt="Tested on Manjaro" src="https://img.shields.io/badge/Manjaro-2ea44f">
  <img alt="Tested on Alpine" src="https://img.shields.io/badge/Alpine-2ea44f">
  <img alt="Tested on OpenWrt" src="https://img.shields.io/badge/OpenWrt-2ea44f">
  <img alt="Tested on FreeBSD" src="https://img.shields.io/badge/FreeBSD-2ea44f">
  <img alt="Tested on Windows 11" src="https://img.shields.io/badge/Windows%2011-2ea44f">
  <img alt="Tested on Windows Server" src="https://img.shields.io/badge/Windows%20Server-2ea44f">
</p>

---

<p align="center"><i>Built by an engineer, for engineers.<br>
Tested by installing real updates on 39 real operating system releases, from Red Hat Enterprise Linux and Windows 11 to FreeBSD and OpenWrt.</i></p>

A machine does not have one thing to update. It has an operating system, a
package manager or two, containers, applications that update themselves and
some that never do. patchbreech finds all of it, shows it on one page, and
installs what you choose, when you choose, on the machines you choose.

<p align="center"><b>Working today: 22 kinds of update, each proved by installing real updates on 39 operating system releases &middot; zero third-party code &middot; the portal needs PostgreSQL &middot; <a href="#the-aim-what-works-today-and-what-is-planned">what is planned</a></b></p>

- **For one computer, too.** `patchbreech install home` needs no portal, no
  database and no account: a window with everything that is out of date on this
  computer, a schedule that waits while you play or talk, uninstalling and
  rolling back. [One computer of your own](docs/HOME.md) has the manual.
- **One page for everything pending.** Every device, what it is missing, which
  of it is a security fix, and what cannot be applied and why.
- **Install what you choose.** One update, the security fixes, or everything;
  now, once at a set time, or on a schedule; on devices you name or on
  everything that carries a tag.
- **Know what installing takes before you install.** Every pending update is
  marked routine, needs a restart, may need a person, or both, with the reason;
  filter by it, tag devices by it, and tell a job to install only the routine
  ones and leave the rest for when somebody is there.
- **Let it patch by itself, on your terms.** A policy installs on its schedule
  what you allow: the security fixes or everything, only the routine ones,
  only after an update has been out for some days, never what you name, and
  only after you approve if you want to be asked.
- **Know which published vulnerabilities you are exposed to.** Every
  vulnerability that a pending update fixes, as its own publisher rates it,
  with the updates that fix it and how many devices still wait.
- **Know what you have.** Every device as an asset, with its maker, model,
  serial number, hardware, system and addresses; every package installed on
  every device; every running container and what is inside it; which systems
  are past their publisher's support; and rules of your own about what must
  and must not be installed.
- **See how it is going over time.** A dashboard of the last month, quarter or
  year: how much of the fleet is up to date, how long updates wait, how many
  vulnerabilities had a fix waiting, and what your jobs did.
- **Built for many devices.** Every long list is read a page at a time,
  searched and put in order; a count of devices is a link to exactly those
  devices; tick some, or all that match, and act on them at once. Save a
  narrowed list as a view, download any list as a spreadsheet, and have the
  portal make that spreadsheet on a schedule and mail you when it is ready.
- **An API for everything else you run.** What the pages show and do, as JSON,
  with keys that act as the person who made them.
- **Roll out carefully.** One device first and the rest only if it finishes
  cleanly, or one at a time, stopping at the first that does not.
- **An update counts only when it is gone.** A device is scanned again after
  an install, and an update still listed is not reported as installed,
  whatever the installer said.
- **Containers are put back if the new one fails.** The old container is kept
  until the new one has proved itself healthy.
- **Devices that cannot run an agent.** An agent looks after them over SSH,
  and they appear as devices of their own.
- **Machines with no way out.** A gateway relays them to the portal and their
  repositories, and keeps each package file so it is downloaded once.
- **People, not a shared password.** Accounts with roles you define, each a
  level in every area of the portal, an optional second factor, sign-in
  through your identity providers if you have them (OpenID Connect or
  SAML 2.0), and a record of who did what.
- **One file, and one thing it needs.** One static binary is the portal, the
  agent, the gateway and a standalone updater, with no runtime and no
  third-party modules. The agent, the gateway and the updater need nothing
  else. The portal needs a PostgreSQL server that you run (tested on versions
  14 and 18): it keeps everything it knows there, and backs it up and restores it
  with its own commands.

## What it looks like

A tour of the portal, six seconds a page. Click it to open it full size.

![A tour of the patchbreech portal: signing in, the dashboard, the devices, one device, the patches, the vulnerabilities they fix, the inventory of devices and of software, the containers, which systems are past their end of support, the rules about software, the reports made on a schedule, the jobs, a roll-out under way, a finished job, the form for a new job, the policies, one policy, the scripts, the tags, the activity log, the logs, the settings, the accounts, the roles and your own account](assets/screens/tour.gif)

One page at a time, full size:
[Sign in](assets/screens/login.png) |
[Dashboard](assets/screens/dashboard.png) |
[Devices](assets/screens/devices.png) |
[A device](assets/screens/device.png) |
[Patches](assets/screens/patches.png) |
[Vulnerabilities](assets/screens/vulnerabilities.png) |
[Inventory](assets/screens/inventory.png) |
[Software](assets/screens/software.png) |
[Containers](assets/screens/containers.png) |
[End of support](assets/screens/support.png) |
[Software rules](assets/screens/rules.png) |
[Reports](assets/screens/reports.png) |
[Jobs](assets/screens/jobs.png) |
[A roll-out](assets/screens/rollout.png) |
[A finished job](assets/screens/job.png) |
[New job](assets/screens/jobform.png) |
[Policies](assets/screens/policies.png) |
[A policy](assets/screens/policy.png) |
[Scripts](assets/screens/scripts.png) |
[Tags](assets/screens/tags.png) |
[Activity](assets/screens/activity.png) |
[Logs](assets/screens/logs.png) |
[Settings](assets/screens/settings.png) |
[Accounts](assets/screens/accounts.png) |
[Roles](assets/screens/roles.png) |
[Your account](assets/screens/account.png)

### One computer of your own

Every program is a patch: the larger, the further it reaches. A patch with a
sign has an update, and its color says how serious it is. The small window
opens from the icon beside the clock.

<p align="center">
  <img src="assets/screens/home.png" alt="The full window of patchbreech on one computer: a quilt of the installed programs, seven of them loose and colored because an update waits, beside the list of those updates and the button that installs them all" width="74%">
  <img src="assets/screens/home-small.png" alt="The small window: the fox in a ring of stitches, seven updates available, three of them security updates, and the button that installs them all" width="22%">
</p>

The pictures are of made-up devices: `sh tools/demo.sh` starts a portal filled
with them, to look around in before any machine of yours is involved.

## Getting started

On the machine that will hold the portal, with an empty PostgreSQL database
whose address, `postgres://user:password@host:5432/name?sslmode=verify-full`,
is in a file:

```sh
./patchbreech portal --listen 127.0.0.1:8480 --data /var/lib/patchbreech-portal \
  --database-file /etc/patchbreech/database
```

Sign in with the token it writes to `admin-token` in its data folder, choose
*Add a device*, and run the command that page shows on each machine:

```sh
echo <token> | patchbreech install agent --portal https://portal.example --enroll-file -
```

The programs, the Linux packages and the Windows installer are on the
[releases page](https://github.com/SkYn3t-Lab/patchbreech/releases). To
build it instead: `go build ./cmd/patchbreech`.

## Documentation

| Document | What it answers |
|---|---|
| [Installing](docs/INSTALL.md) | How to put an agent, a gateway or a portal on a machine as a service, one at a time or for an organization. |
| [One computer of your own](docs/HOME.md) | A page for one computer, with no portal and no account, a command for everything the page does, and the same as tools for an AI assistant (`patchbreech home mcp`). |
| [The portal and its agents](docs/PORTAL.md) | What each page is for, accounts and roles, secrets, mail, devices with no agent, machines with no way out. |
| [Finding and installing updates](docs/UPDATES.md) | What each kind of update does, what installing takes, policies, and the logs. |
| [Vulnerabilities and the inventory](docs/VULNERABILITIES-AND-INVENTORY.md) | What a scan finds out besides updates. |
| [The container updater](docs/CONTAINERS.md) | How containers are updated, and its settings and labels when it runs alone. |
| [The API](docs/API.md) | Every path, field and status. Its description for tools is [openapi.json](docs/openapi.json), in OpenAPI 3.1. |
| [For an AI assistant](docs/MCP.md) | `patchbreech mcp`: an assistant uses a portal through the Model Context Protocol, with an API key and no more than that key may do. |
| [Backups](docs/BACKUP.md) | Backing a portal up, restoring it and moving it. |
| [Features](docs/FEATURES.md) | Every item, done and planned, and how far each is. |
| [Architecture](docs/ARCHITECTURE.md) | How it is built, and why. |
| [Tests](docs/TESTS.md) | What is tested, and how to run it. |
| [Security policy](SECURITY.md) | How to report a hole in patchbreech itself. |

## The aim, what works today, and what is planned

**The aim is every operating system and every kind of update**: whatever a
machine carries that can be out of date, on whatever it runs, found and
patched from one place. It is not there yet, and this section says exactly
how far it is.

### Working today

**Tested on** means real updates are installed there through the portal.
**Compatible with** means the same package manager, so the same code; these
are next in line for a test system of their own. Three kinds of update run
on every Linux system in the table and were not proved on each: snap on
Ubuntu 24.04, and flatpak and containers on a Docker engine on Ubuntu, Debian,
Fedora, AlmaLinux, Rocky Linux, openSUSE Leap and Tumbleweed, Arch Linux and
Alpine. Over SSH an agent does a machine's package manager and
base system; snap, flatpak and containers need an agent on the machine.

| Tested on | Compatible with | Kinds of update | How |
|---|---|---|---|
| Ubuntu 20.04, 22.04 and 24.04, Debian 11, 12 and 13, Proxmox VE 9 | other releases and relatives of each | apt, snap, flatpak, containers | agent, or over SSH |
| Red Hat Enterprise Linux 8 and 9, CentOS Stream 9, Rocky Linux 8 and 9, AlmaLinux 8 and 9, Oracle Linux 8 and 9, Amazon Linux 2023, Fedora 40 and 42, Mageia 9 | other releases of each | dnf (versions 4 and 5), flatpak, containers | agent, or over SSH |
| SUSE Linux Enterprise 15 SP5, openSUSE Leap 15.5 and 15.6, openSUSE Tumbleweed | other releases of each | zypper, containers | agent, or over SSH |
| Amazon Linux 2 | Red Hat Enterprise Linux 7, CentOS 7 and what else was built before dnf | yum | agent, or over SSH |
| Arch Linux, Manjaro | EndeavourOS and other relatives | pacman, containers | agent, or over SSH |
| Alpine 3.18, 3.19, 3.20 and 3.21 | other Alpine releases | apk, containers | agent, or over SSH |
| Windows 11, Windows Server 2025 | Windows 10, Windows Server 2016 to 2022 | Windows Update, and winget (on Windows Server through Microsoft's PowerShell module, where winget itself cannot start from the system account) | agent |
| FreeBSD 14.4 | earlier FreeBSD releases | freebsd-update for the base system, pkg for applications | agent, or over SSH |
| FreeBSD 15.0 | | pkg, for the base system and applications alike | agent, or over SSH |
| OpenWrt 22.03, 23.05 and 24.10 | other releases that use opkg | opkg | over SSH from an agent elsewhere, or on the device |
| OpenWrt 25.12 | later releases, which use apk | apk | over SSH from an agent elsewhere, or on the device |

And around them: the portal with jobs, schedules, roll-outs, scripts, tags,
accounts with roles and a second factor, single sign-on through
identity providers by OpenID Connect or SAML 2.0, an activity record,
logs kept for
thirty days, a settings page, a spreadsheet of everything pending; devices
with no agent; a gateway for machines with no way out; restart-needed
detection on every system above; security marking on apt, dnf, zypper, pkg,
freebsd-update and Windows Update; a mark on every update saying what
installing it takes; policies that patch by themselves; an inventory of every
device and of the software on it; an API for other programs; the published
vulnerabilities that pending updates fix, on apt, dnf, zypper, apk, pacman, pkg and
Windows Update; a gateway that is also a mirror for container registries;
API keys with a scope;
the running containers of every device and what is inside each; a page of
the systems past their publisher's support; rules about software that must
or must not be installed; packages whose installation did not finish, on
Debian's family and Alpine, named on their device with what to run; what
became of every update a job was asked for, with the installer's own words
when one failed; dashboards of how the fleet has stood day by day;
saved views; reports made on a schedule, with mail when one is ready; mail
through a server you name; work on many devices at once from the Devices
page; long lists read a page at a time; a PostgreSQL database the portal
backs up and restores itself; and every secret given in a file.

### Planned

Nothing below works yet. It is listed so that nobody has to guess.

| What | Notes |
|---|---|
| macOS | **Built, and waiting for its first Mac.** The agent finds and installs macOS's own updates (softwareupdate) and Homebrew's formulae and casks, runs as a service of launchd, and installs with the same one line as on Linux. It is written from the tools' documentation and held to it by tests; it has not yet run on a Mac, so nothing above counts it. `docs/INSTALL.md` says how to try it. |
| Systems built on FreeBSD | OPNsense, pfSense and TrueNAS, each with its own way of updating itself beside pkg; DragonFly BSD. |
| Other BSD | OpenBSD (syspatch and pkg_add), NetBSD (pkgin and sysupgrade). |
| More Linux families | Slackware (slackpkg), OpenMandriva (dnf), NixOS (Nix), Guix System (Guix), Gentoo (Portage) and Void Linux (xbps). |
| Hypervisors | XCP-ng (yum, which the agent speaks; not proved there), VMware ESXi (its own image profiles), Hyper-V Server (Windows Update). Proxmox VE works today: it is in the table above. |
| Storage and home-server appliances | Synology DSM, QNAP, Unraid: report-only by default. |
| Older Windows | Windows 7, Windows 8.1 and Windows Server before 2016, which Windows Update still describes and the agent has never been run on. |
| Other Unix | Solaris and illumos, AIX, HP-UX. |
| Phones, tablets and Chromebooks | Android, ChromeOS, iOS and iPadOS. None of them lets a program install system updates, so this is reporting what a device runs and what waits, through a management service. |
| Firmware and drivers | On Windows, HP and Lenovo are written from their makers' documents and tools, and have never installed anything on a real machine of theirs. Makers other than those two and Dell are not begun. |
| Network gear | Switches, access points, routers and firewalls with only a management interface, such as Cisco IOS, Junos, RouterOS and FortiOS: report-only by default. |
| More Windows sources | Chocolatey, Scoop, Office, drivers from Windows Update. |
| More sources on Linux | AppImage, Homebrew on Linux, and Nix or Guix used on another system. |
| Inside containers and images | Today a container is replaced when a newer image exists, and the packages inside each running container are listed. What its operating system has newer packages of is listed too, with what helps. So is what pip, npm and gem in the image say is out of date. Planned: the same for Go modules and jars, and a patch in place that is marked as lost when the container is recreated. |
| Dependencies of projects | The lockfiles of your own projects in a folder you name (go.mod, package-lock.json, requirements.txt and the like) that have newer or fixed versions. |
| Other container engines | Podman, containerd on its own, Kubernetes workloads. |
| Everything else a machine carries | Language toolchains and their global tools (pip, npm, cargo, go, gem), editors and their plugins, security data such as antivirus signatures, git checkouts that follow a branch. |
| Knowing more about each update | What an update fixes on snap, flatpak, winget, opkg and inside containers, and on a FreeBSD base system; vulnerabilities nobody has published a fix for; what a pending Windows update fixes, proved on one (Windows Update states it for some updates and the machine tested had none pending). |
| Knowing more about each machine | Whether what is installed inside running containers, which the Containers page lists, is out of date. |
| Telling people | A message by mail or chat when a job starts and finishes; reports mailed as an attachment; progress toward a goal with a due date. |

`docs/FEATURES.md` has every item, done and planned, and says how far each
one has been proved.

## How it fits together

| Role | Command | What it is |
|---|---|---|
| Portal | `patchbreech portal` | The page and the API. It holds the devices, what each has pending, the jobs and the record of what was done. It decides; it never touches a device itself. |
| Agent | `patchbreech agent` | Runs on each machine. It scans, reports, and carries out the work the portal hands it. It connects outward and listens on nothing. |
| Gateway | `patchbreech gateway` | A proxy and mirror for machines with no direct way out, which keeps the package files it fetches. |
| Standalone | `patchbreech run` | The container updater on one machine with no portal: a schedule, local settings, a log line per run. |

## Where things are

| Path | What it holds |
|---|---|
| `cmd/patchbreech/` | The entry point: the subcommands, and the standalone updater's schedule. |
| `internal/agent/` | The agent: scanning, talking to the portal, and looking after devices that cannot run one. |
| `internal/updates/` | Finding and applying updates, one file for each kind (`apt.go`, `dnf.go`, and so on), with the containers, what an update fixes, and carrying out the steps of a job. |
| `internal/portal/` | The portal: its state and API, jobs and tags, its pages (`web/`) and the steps of its database (`migrations/`). |
| `internal/gateway/` | The gateway, and its mirror for container registries. |
| `internal/mcp/` | The server of the Model Context Protocol, a client of the portal's API. |
| `internal/support/` | End-of-support dates for systems, and rules about software. |
| `internal/guests/` | Virtual machines, shut down before their machine restarts and started after it. |
| `internal/services/` | Installing any part as a service of the machine. |
| `internal/model/` | What travels between an agent and a portal. |
| `internal/postgres/` | A PostgreSQL client on the standard library. |
| `internal/hostos/`, `logs/`, `cron/`, `environ/`, `text/`, `version/` | Running commands, the log, schedules, settings, words, and the version. |
| `docs/` | The manual: see [Documentation](#documentation). `openapi.json` there is part of the program (`embed.go`). |
| `tests/` | End-to-end tests, most of them a shell script that takes the built binary, with what they share beside them; `tests/browser/` drives a real browser. |
| `tools/` | The scripts that build the Windows installer and the Linux packages, and the scripts that make the images in `assets/`: the banner and icon, the tour (`demo.sh`, then `readme-shots.py`, then `make-tour.py`), and the pictures of patchbreech for one computer (`home-shots.py`). |
| `assets/` | The banner, the icon and the pictures of the portal. |

## License

patchbreech is free software under the MIT License (`LICENSE`).
The page for one computer uses two typefaces, Rokkitt and Hanken Grotesk, which
are under the SIL Open Font License; it is beside them in `internal/home/web`.
