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

<p align="center"><b>Working today: 15 kinds of update, each proved by installing real updates on 39 operating system releases &middot; zero third-party code &middot; the portal needs PostgreSQL &middot; <a href="#the-aim-what-works-today-and-what-is-planned">what is planned</a></b></p>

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
- **Know how each machine is set up.** Every scan checks the machine's
  security settings (56 checks on Linux, 46 on Windows, 50 on FreeBSD) and
  says what it found, why it matters and how to put it right.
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

![A tour of the patchbreech portal: signing in, the dashboard, the devices, one device, the patches, the vulnerabilities they fix, the security settings, the inventory of devices and of software, the containers, which systems are past their end of support, the rules about software, the reports made on a schedule, the jobs, a roll-out under way, a finished job, the form for a new job, the policies, one policy, the scripts, the tags, the activity log, the logs, the settings, the accounts, the roles and your own account](assets/screens/tour.gif)

One page at a time, full size:
[Sign in](assets/screens/login.png) |
[Dashboard](assets/screens/dashboard.png) |
[Devices](assets/screens/devices.png) |
[A device](assets/screens/device.png) |
[Patches](assets/screens/patches.png) |
[Vulnerabilities](assets/screens/vulnerabilities.png) |
[Security settings](assets/screens/security-settings.png) |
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

The pictures are of made-up devices: `sh tools/demo.sh` starts a portal filled
with them, to look around in before any machine of yours is involved.

## The pages

The menu at the side has nine entries and never has to be scrolled:
Dashboard, Devices, Patches, Security settings, Inventory, Jobs, Tags,
Reports and Admin. An entry that is more than one page shows its pages as
tabs at the top of each of them: Patches has
what no policy covers, what is held and the vulnerabilities; Inventory has the assets, the software, the
containers, the end of support and the software rules; Jobs has the
policies and the scripts; Admin has the settings, the accounts, the roles,
the activity record and the logs. You see only the entries and tabs your
role may use.

| Page | What you do there |
|---|---|
| **Dashboard** | One page for where the fleet stands and how it has gone. First, now: how many devices are up to date, have updates or security fixes pending, need a restart or have stopped reporting, and what the last week's jobs did; every count of devices leads to exactly those devices. These are counted of the devices reporting now: one that has stopped reporting is counted as that alone, not by a report weeks old. Then, over a month, a quarter or a year: the part of your devices that is up to date and the part with no security fix pending, how long updates waited before they were gone from a device (by how serious their publisher rated them), how many published vulnerabilities had a fix waiting, and what your jobs installed and what failed. Then what is pending by kind of update and by system, and how each tag of a group you choose, such as every site or every ring, stands and compares with where it was. Download the numbers as a spreadsheet. |
| **Devices** | Find a device, see what it is missing and which tags it carries, add a new one, and download the devices you found as a spreadsheet. Put the list in another order: by name, the one silent longest first, or the most pending first. Tick several devices, or all that a search leaves, and check them for updates, put a tag on them or take it off, or open a job for them. |
| **A device** | Tick updates and install them, install only the security fixes or everything, check again, run a saved script, restart it, and set its tags. **Packages** opens everything installed on it, with the update that waits for each package beside it: tick the packages and update those. |
| **Vulnerabilities** | Every published vulnerability that a pending update fixes, the most serious and most widespread first, with the updates that fix it and how many devices still wait, a count that leads to those devices. Each update's own publisher is the source; nothing is guessed. Download it as a spreadsheet. |
| **Security settings** | See how each device's last scan found the machine's security settings: every check with how many devices failed it, could not read it, passed it and are not subject to it, each count leading to those devices, and every device with its own counts. Open a check on a device for what was found, why it matters and how to put it right. Filter by result, device and words, and download it as a spreadsheet. |
| **Inventory** | Find a device by maker, model, serial number, system or address, and a piece of software by name across every device, with the versions in use, on how many devices it is, a count that leads to them, and on how many an update waits for it; **Update everywhere** opens a job for those devices. A package whose updates go by more than one name (two architectures, two branches of a flatpak) shows each name with its own count and its own button. Download either as a spreadsheet. |
| **Containers** | See which containers run on which device, from which image, what system each is built on and how many packages are inside it, and which could not be read and why. Open one for its packages and their versions. Filter by device, by system and by a name, a package's included, and download it as a spreadsheet. |
| **End of support** | See which devices run a system its publisher no longer supports, which will within half a year, and which cannot be placed, each with the date, the days left and the publisher's own page. Download it as a spreadsheet. |
| **Software rules** | Say what must not be installed, what must be, and what must be at least a version, everywhere or on the devices of one tag, and see which devices break each rule and which could not be checked. A rule reports; it changes nothing on a device. |
| **Not covered** | See every pending update that nothing here will install, and why: its device has no policy, no policy on the device takes it, or it cannot be installed without a person. Each line counts its devices and leads to them, the Dashboard page counts the devices, and a device's own page says beside each such update why each policy leaves it. Filter by reason, search by name, download it as a spreadsheet. |
| **Patches** | See every pending update across every device, security fixes first, each marked with what installing it takes and with how many devices need it, a count that leads to them. Filter by that mark, tick some and install them now on every device that needs them, or turn them into a job. Download the list as a spreadsheet. |
| **Policies** | Make the standing rules that patch by themselves, see what each would install if it ran now, and approve the ones that ask first. |
| **Jobs** | Plan work: which devices or tags, which updates, scripts before and after, now or once or on a schedule, a window, retries, a restart if one is needed, and a roll-out across the devices. |
| **A job** | Watch it run device by device, read each step's output, run it again, copy it or delete it. See how many of its runs failed, are under way and are done, and narrow the list to any of those. A roll-out shows which devices are done, working and held. |
| **Scripts** | Keep the scripts that jobs run before and after installing. A device runs them only if its agent was started to allow it. |
| **Tags** | Group devices: tags you put on by hand, and tags a device gets by itself from a rule, such as its system or having a security fix pending. A name with a colon in it, such as `site:berlin`, puts the tag in a group, here `site`, and the page is browsed a group at a time and searched. Each tag says how many devices carry it, and the count leads to them. |
| **Reports** | Have the portal make the spreadsheet of a list, whole or as one of your saved views narrows it, every day, week or month, and keep the newest few here to download. A report is made as its owner would be shown the page, so it holds only what its owner may see. Tick "Send me mail when it is made" and the portal mails you each time: that it was made, how many lines it has, and a link to this page. The report itself is not attached, so whoever follows the link signs in. |
| **Activity** | Read what was done, by whom, newest first, a page at a time for as long as it is kept; search it by what was done, by who did it and by day; download what you found as a spreadsheet. |
| **Logs** | Read the portal's own log and each device's, a day at a time for as long as they are kept, filter by level, search the whole of a day for a piece of text, find a device's log by its name, and download, when something has gone wrong. Admins only. |
| **Settings** | Change what the portal does without restarting it: how long logs are kept and how much is written, how often agents scan, how long a session and a token last, when sign-ins pause, when a silent device is given up on, and three rules for cleaning up. Two are off until you set them: ending the access of a device that has been silent for long, and removing jobs that ran once long ago. The third is on from the start: a device is removed altogether 30 days after its access was ended, with its runs and the devices it looked after, and you can change the days or switch it off. The page says what the next daily pass would take before it takes it. Every value is checked, shows its default and can be put back. Admins only. |
| **Accounts** | Give each person a name, an email address, a password and a role, turn a second factor off for someone who lost theirs, and end an account's connections to sign-in providers. |
| **Sign-in providers** | Add your organization's identity providers, by OpenID Connect or SAML 2.0: each is one more button on the sign-in page. The page says whether each can be used, what is missing if not, and the addresses to give the provider. Admins only. |
| **Roles** | Make, change and delete roles: each is a name and a level (no access, read, read and write) in every area of the portal. Viewer, operator and admin are built in. |
| **The long lists** | Devices, patches, vulnerabilities, security settings, the inventory, software, containers, tags, end of support, a job's runs and the activity record are read through a page at a time, and each says which lines of how many it shows. Narrow one of them, by a search, a tag or a filter, and save what it shows under a name: the view is then one press away above that page, and yours alone until you share it. Jobs, policies, scripts, accounts and roles are listed whole. |
| **Your account** | Click your name. Everything that is yours alone is here: the name you are shown by, your email address, your picture, the views you saved, how the portal looks to you (one of ten color themes drawn from the banner, each in a dark and a light version, and dark, light, or the same as your device), your password, your second factor, and the browsers you are signed in on, with a button to sign out of the others. Your appearance is kept with your account and follows you to every browser. |
| **Sign in** | With an account's name or its email address, a password and a code if the account has a second factor, with a box to stay signed in on that browser; with one button through an identity provider of yours, once it is added and you have connected your account to it; or, on the other side of the switch, with the administrator token. |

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
Ubuntu 24.04, and flatpak and containers on a Docker engine on Ubuntu 24.04
and Rocky Linux 9. Over SSH an agent does a machine's package manager and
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
| OpenWrt 25.12 | later releases, which use apk | apk | on the device; over SSH it is asked as Alpine is, which was not tried on OpenWrt |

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
security settings checked on every scan of a Linux, Windows or FreeBSD
machine, with a page of the results across devices; API keys with a scope;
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
| Firmware and drivers | The tools of makers other than Dell on Windows. |
| Network gear | Switches, access points, routers and firewalls with only a management interface, such as Cisco IOS, Junos, RouterOS and FortiOS: report-only by default. |
| More Windows sources | Chocolatey, Scoop, the Microsoft Store, Office, drivers from Windows Update. |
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

## What each kind of update does

| Kind | Where | What it does |
|---|---|---|
| Containers | Docker | Replaces a container when its image has a newer version; what is out of date inside a container is planned. Pulls only when the tag's digest has changed, recreates the container with the same settings, puts the old one back if the new one fails. |
| apt | Debian, Ubuntu and relatives | Scan with security marking and kept-back packages; installs the chosen packages and nothing else. A package dpkg left unfinished (half-installed, unpacked, half-configured, waiting on triggers) is reported as that, never as an update: its device's page names it with the command that sees to it, no job picks it, and the device is not up to date while it has one. |
| dnf | Fedora, Red Hat Enterprise Linux and relatives | Versions 4 and 5, with security marking. |
| yum | Amazon Linux 2 and what else was built before dnf | Scan, refresh, install, and which published vulnerabilities each update fixes with their publisher's rating. It stands aside where yum is dnf's other name. |
| zypper | openSUSE, SUSE | Scan with security marking, refresh, install. |
| pacman | Arch and relatives | Whole-system upgrades only, because Arch supports nothing else; the package lists are refreshed into a private copy so the system is never left half-refreshed. |
| apk | Alpine, and OpenWrt from 25.12 | Scan, refresh, install. A package apk marked as broken, after its script failed, is reported as one whose installation did not finish, with `apk fix` and its name, and a job records it failed. |
| opkg | OpenWrt | On the device, or from an agent on another machine. |
| openwrt | OpenWrt | Whether a newer release of OpenWrt exists than the one the machine runs, by the list OpenWrt publishes at `downloads.openwrt.org/.versions.json`, which the machine fetches: the newest of its own series first, then the stable release. Reported as one update that cannot be installed automatically, because a release is installed by writing a new image of the whole system, which is not done from here. A snapshot is measured against nothing; a list that cannot be fetched is "could not be checked". |
| vendor-release | every system | Programs that come as a file on their maker's release page, each defined once on the portal: see "Programs from their maker's release page". Not yet proved on a real machine. |
| patchbreech | an agent's machine | The agent's own program, from the portal it reports to: see "The agent's own program". Not yet proved on a real machine through a portal. |
| git | every system | Checkouts of a Git repository that follow a branch or version tags: see "Software that runs from a Git checkout". Not yet proved on a real machine through a portal. |
| fwupd | Linux | Firmware of the machine and its devices, where fwupd is installed and the maker publishes it. A job or a policy installs it only when it names this kind. Not yet proved on real hardware. |
| dell-update | Windows on Dell machines | Firmware and drivers, where Dell Command \| Update is installed, by type and only by a job or a policy that names this kind. Not yet proved on a real machine through a portal. |
| pkg | FreeBSD | The applications, and from FreeBSD 15 the base system too. |
| freebsd-update | FreeBSD before 15 | The base system, as one update with its patch level. |
| snap, flatpak | Linux | Scan and install. |
| Windows Update | Windows | Scan with security marking, install, restart-needed detection. |
| winget | Windows | Applications. Where winget cannot start as the agent runs it, as on Windows Server, the agent asks through Microsoft's `Microsoft.WinGet.Client` module under PowerShell 7, and says what to install when either is missing. From the system account it installs for the whole machine, and counts an update as installed only when the package is at that version afterward. An update winget lists and does not offer is shown as held back, with the reason. |
| winget-user | Windows | Programs installed for one person, which winget does not list for the system account: OneDrive is one. An agent that runs as the system account asks winget as each person who has a profile on the machine, and installs as them, without their password and without administrative rights. Nobody has to be signed in or asked to. A packaged application (MSIX), such as Outlook or Windows Terminal, has its new version installed for the machine at once, and an account that is signed out moves to it while its person signs in, with nothing left to download. An account of a domain is built and was not yet tried on a real machine. |

**What could not be checked is never called up to date.** A package manager
can pass over a source that does not answer and end as if all were well, and
from an old list nothing seems to be pending. The agent refreshes each list
itself, every six hours and before a job installs, and notices when one
source of several did not answer. A kind whose list is more than two days
old, or winget's index when it was made more than a week ago, is reported as
"could not be checked", with the reason, on the device's page and in the
API; such a device is not counted as up to date, and a job that could not
check a kind it was to install does not end as done.
`patchbreech scan --refresh` does the same by hand.

Whether a machine has to be restarted to finish its updates is reported on
all of them. `docs/FEATURES.md` lists what is done and what is planned, and
says how far each thing has been proved; `docs/ARCHITECTURE.md` describes the
design.

## How it fits together

| Role | Command | What it is |
|---|---|---|
| Portal | `patchbreech portal` | The page and the API. It holds the devices, what each has pending, the jobs and the record of what was done. It decides; it never touches a device itself. |
| Agent | `patchbreech agent` | Runs on each machine. It scans, reports, and carries out the work the portal hands it. It connects outward and listens on nothing. |
| Gateway | `patchbreech gateway` | A proxy and mirror for machines with no direct way out, which keeps the package files it fetches. |
| Standalone | `patchbreech run` | The container updater on one machine with no portal: a schedule, local settings, a log line per run. |

## The portal and its agents

```sh
# On the machine that will hold the portal, with a PostgreSQL database for it:
./patchbreech portal --listen 127.0.0.1:8480 --data /var/lib/patchbreech-portal \
  --database-file /etc/patchbreech/database
```

The portal keeps everything in one PostgreSQL database, which it reaches
with a client of its own. The file named holds the database's address, as
`postgres://user:password@host:5432/name?sslmode=verify-full`. A file is
how every secret is given to patchbreech ([Secrets](#secrets) says why);
`PATCHBREECH_DATABASE_FILE` names the file from the environment. The
portal makes its tables when it starts. It refuses
`sslmode=require` on its own, which encrypts without proving which server
answers: use `verify-full`, or say what `channel_binding` is to be.

One portal writes to a database at a time. While the database cannot be
reached, pages answer 503 and agents send again what was not taken. The
data folder holds the log files and, on first start, the administrator
token. A portal from a version that kept files there is read into the
database once, when a portal is first started on an empty database with
`--data` naming that folder. `docs/BACKUP.md` says how to back a portal
up, restore it and move it.

On first start the portal writes an administrator token to the file
`admin-token` in its data directory. Sign in with it, choose *Add a device*,
and run the command it shows on each machine. Should the token be lost and
no admin account be left to sign in with, stop the portal and run
`patchbreech portal new-admin-token <file>` with the database's address:
it writes a new token to that file and ends the old one.

```sh
echo <token> | patchbreech install agent --portal https://portal.example --enroll-file -
```

That installs the agent as a service. The token is read from standard
input, so it is not in the machine's list of running programs.
`--enroll-file /path/to/file` reads it from a file instead. A token
enrolls one machine and lasts a day unless you make one for many
machines ([Installing it](#installing-it-on-one-machine-or-ten-thousand)).

The agent scans the machine, reports what is pending, and repeats every hour
(`--interval`). The portal lists every device, when it last reported, what
is pending on it, how much of that is security fixes, and whether it needs
a restart. It shows a device as having stopped reporting once two scans are missed.

### Installing it, on one machine or ten thousand

Every way below ends the same: the agent is a service that starts with
the machine and is started again if it stops, and the machine is on the
Devices page.

**One token for a whole site.** On the Add a device page, make a token
that enrolls as many machines as you say (up to 100,000), for a day, a
week, a month or ninety days, and gives each the tags you choose. The
page lists the tokens in force with how many machines each has enrolled,
and withdraws one at once. Put the token in a file your deployment tool
can read; every way below takes it from that file.

**One line, nothing to carry.** The portal hands out its own program. On
Linux and FreeBSD:

```
curl -fsS https://portal.example/install.sh | sudo sh -s -- --enroll-file /path/to/token
```

On Windows, in PowerShell opened as administrator:

```
Invoke-WebRequest -UseBasicParsing https://portal.example/install.ps1 -OutFile install.ps1
powershell -ExecutionPolicy Bypass -File .\install.ps1 --enroll-file C:\path\token.txt
```

The script works out which program the machine needs, fetches it from
your portal, checks it against the portal's SHA-256 sum, and installs it.

**A package, for the tool you already deploy with.**

| For | Package | Installed by |
|---|---|---|
| Debian, Ubuntu and relatives | `patchbreech_<version>_amd64.deb`, `_arm64.deb` | apt, Ansible, Puppet, a repository of your own (`tools/repository.sh` builds one, signed when you give it a key) |
| Red Hat's family | `patchbreech-<version>-1.x86_64.rpm`, `.aarch64.rpm` | dnf, Ansible, Puppet, Satellite, a repository of your own (`tools/repository.sh`, with each package signed too when you give it a key, so dnf checks the package as well as the index) |
| Windows | `patchbreech-agent-<version>.msi` | Group Policy, Intune, Configuration Manager |

A deployment tool writes the portal's address and the token to two files
and installs the package; the package starts the agent, which enrolls the
machine. On Windows it is one command with no window:

```
msiexec /i patchbreech-agent-<version>.msi /qn PORTAL=https://portal.example TOKENFILE=C:\path\token.txt
```

**One command, where you already have the program.** It installs any
part (agent, gateway or portal) as a service of the machine's own service
manager:

```
patchbreech install agent --portal https://portal.example --enroll-file token.txt
```

| Way | Proved by installing a real agent on |
|---|---|
| One line from the portal | Ubuntu 24.04, Alpine 3.20, FreeBSD 15 and Windows 11 with Microsoft Defender on |
| `.deb` | Ubuntu 24.04, with apt |
| `.rpm` | Rocky Linux 9.4, with dnf |
| `.msi` | Windows 11 with Microsoft Defender on |
| `patchbreech install` | Ubuntu 24.04 (systemd), Alpine 3.20 (OpenRC), FreeBSD 15 (rc.d), Windows 11 (a Windows service) |

Not there yet: the project's own release files are not signed (you sign
the `.rpm` packages and your repository with a key of yours), the project
hosts no package repository (you build your own from the packages), and
the arm64 packages are built and have been installed nowhere. `docs/INSTALL.md` has every option.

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
  if a fresh scan no longer lists it, whatever the installer said. When the
  installer reported a failure, an update that is no longer listed is not
  taken for installed either: the agent looks at the machine (apt, dnf, yum,
  zypper, apk, containers and winget's PowerShell module can be asked) and
  records it as installed or failed by what is there. Where nothing can
  tell, it is recorded as **unconfirmed**, a state of its own that the
  job's page explains and the Dashboard counts apart from installed and
  failed. A failed update says why: what was found on the machine, how the
  install ended, and the end of what the installer printed, the package's
  own script included. An installed update whose install script reported
  an error says so beside it.
- **Roll-out:** a job reaches its devices all at once, one first and then
  the rest, or one at a time, in order of name. The next devices get their
  turn only when the ones before finished cleanly; otherwise the roll-out
  stops and the devices still waiting are skipped.
- **Restarts:** never, only if an update requires it, or always. A machine
  that runs virtual machines shuts them down first and starts them again
  after it: see "Restarting a machine with virtual machines on it".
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

In these tables a variable is written without its prefix: `LISTEN` is
`PATCHBREECH_LISTEN`.

| Portal flag | Variable | Meaning |
|---|---|---|
| `--listen` | `LISTEN` | Address to listen on. Default `127.0.0.1:8480`, this machine only. |
| `--data` | `DATA` | Directory for the portal's state. |
| `--tls-cert`, `--tls-key` | `TLS_CERT`, `TLS_KEY` | Serve HTTPS directly with this certificate. |
| `--behind-proxy` | `BEHIND_PROXY` | A reverse proxy in front terminates TLS. |
| `--programs` | `PROGRAMS` | A folder of the program built for each system, which the portal hands out with its install scripts. The container image has one at `/programs`. |

| Agent flag | Variable | Meaning |
|---|---|---|
| `--portal` | `PORTAL` | Address of the portal. Must be `https` unless it is this same machine. |
| `--enroll-file` | `ENROLL_FILE` | A file that holds a token from the portal's Add a device page, or `-` to read it from standard input. Needed the first time only. |
| `--state` | `STATE` | File that holds the device's identity. |
| `--interval` | `INTERVAL` | Seconds between scans, give or take a tenth: each agent's waits have a random part, so that a fleet started together does not report together. Default 3600. |
| `--ca` | `CA` | Extra certificate authority to trust for the portal. |
| `--poll` | `POLL` | Seconds between asking the portal for work, give or take a fifth. Default 30. |
| `--targets` | `TARGETS` | File listing devices without an agent that this agent looks after. |
| `--proxy` | `PROXY` | Gateway to reach the portal and package repositories through. |
| `--allow-scripts` | `ALLOW_SCRIPTS` | Let the portal run its saved scripts on this device. |
| `--allow-reboot` | `ALLOW_REBOOT` | Let the portal restart this device. |
| `--once` | | Scan, report, do any waiting work once, then exit. |

What keeps this safe: agents connect outward and listen on nothing; every
secret is stored by the portal only as a hash; a report carries names and
versions, never settings; work is sent as one of five fixed kinds of step;
scripts and restarts need the device's own consent; and the portal's pages
load nothing from any other site, and run only two small scripts that the
portal itself serves, for choosing from long lists and for placing a
picture.

### Secrets

Every secret you hand to patchbreech as it starts is handed over the same
way: in a file, named by a flag that ends in `-file` or by the variable of
the same name. A file is what a container's secrets and a service's
credentials are (`/run/secrets/...`, systemd's `LoadCredential=`), only the
program reads it, and it is in nobody's list of running programs.

| Secret | How it is given | Where it is kept |
|---|---|---|
| The database's address, which holds a password | `--database-file`, `PATCHBREECH_DATABASE_FILE` | Nowhere: read at each start. Never logged, never repeated in a message. |
| An agent's enrollment token | `--enroll-file`, `PATCHBREECH_ENROLL_FILE`; `-` is standard input | In the portal as a hash, until it has enrolled the machines it was made for, its last day has passed or it is withdrawn. Shown once, when it is made. |
| The administrator token | Written by the portal at its first start to `admin-token` in its data folder, for its owner alone to read (mode 0600), and by `portal new-admin-token <file>` | In the portal as a hash. Read the file, keep the token somewhere safe, delete the file. |
| An agent's identity | Made at enrollment and written to the agent's state file, for its owner alone (mode 0600) | In the portal as a hash. |
| The password the portal signs in to its mail server with | `--mail-password-file`, `PATCHBREECH_MAIL_PASSWORD_FILE` | Nowhere: read at each start. Not on the Settings page, where the rest of mail is, and not in the database or a backup. |
| The client secret each OpenID Connect identity provider gave the portal, for single sign-on | A file of its own in the folder named with `--sso-secrets`, `PATCHBREECH_SSO_SECRETS` | Nowhere: read from its file at each sign-in. The Sign-in providers page holds the file's name, never the secret, and neither the database nor a backup holds it. |
| A password, an API key, a session | Typed on a page, or shown once on the page that made it | As a hash. An API key is never shown again. |
| The TLS key, when the portal serves HTTPS itself | `--tls-key`, a file | Nowhere: read at each start. |

A secret typed into the command that starts patchbreech is refused, and
nothing is done with it: `--database` with an address that has a password
in it, and `--enroll`. A command line can be read by every user of the
machine for as long as the program runs, and it stays in the shell's
history. The message says which flag takes the file instead.

The database's address and the enrollment token can still be given as they
are in the environment, in `PATCHBREECH_DATABASE` or
`PATCHBREECH_ENROLL_TOKEN`, as they were before this rule. The environment
is handed down to every program the portal or the agent starts, so a
secret given that way is used and the log says, once at each start, how to
give it in a file instead. A backup holds the hashes and the saved scripts: keep it
where only you can read it.

### When updating stops

Updating can stop without anything failing, and then nothing says so: a
machine goes quiet, a package source stops answering, an update waits for
weeks because nothing that runs takes it, a policy is left covering no
device. The Dashboard page counts each of these, and each count leads to
the devices or the policies it is about:

- devices that have **stopped reporting**;
- devices that **could not check everything**, with the reason on each
  device's page;
- devices **where an update has waited 30 days or longer**, whatever the
  reason: no policy covers the device, the update is held back, or what
  should install it has stopped. The days are a setting, and nought
  switches the count off;
- **policies that are not doing their work**: one that covers no device,
  one whose run was not approved in time, one whose last run no device
  took. The Policies page says which it is.

To be told by mail, tick "Tell me by mail when updating stops somewhere" on
your account page; the account needs an email address and a role that may
see the devices. The portal looks every ten minutes and sends one message
when something new needs attention, with what is new, where to see it and
how things stand in all. It never sends one message a device, and what you
were told of is not sent again. So that a laptop switched off overnight is
not news, mail about a silent device waits until it has been silent for 24
hours, and mail about a kind of update that cannot be checked for 24 hours
too; both are settings, under Watching. A message that could not be sent is
tried again at the next look, and your account page says why it could not.

### What nothing installs

A policy installs what it chooses on the devices it covers, and says
nothing of the rest. The rest is where updates are forgotten: a machine
that was never put under a policy, a program from its publisher's own
repository on a machine whose policy installs security fixes only, a
kernel on a machine whose policy leaves whatever needs a restart, a
package held back, a container pinned by digest. Each of those stays
pending for as long as nobody looks.

The **Not covered** page, under Patches, lists every one of them. A
pending update is covered when a policy that is switched on covers its
device and would choose it; everything else is on the page, with one of
three reasons, and after them a fourth kind of line that is no pending
update at all:

- **on a device no policy covers**;
- **taken by no policy on its device**: the device has policies, and each
  of them leaves this update. The device's own page says why beside the
  update, one sentence a policy, such as "Nightly: it installs security
  fixes only, and this is not marked as one";
- **cannot be installed automatically**, with what the machine says of
  it: held back, pinned, started from an image that names no tag;
- **known to no package manager**: a program put on the machine by hand.
  A scan looks at what stands in `/usr/local/bin`, `/usr/local/sbin` and
  `/opt` and asks the machine's package manager who owns each; what
  nobody owns is reported as software of the kind `file`, by its path,
  with the day it was last changed. Nothing can say whether a newer one
  exists, which is why it is listed: somebody installed it once, and
  nothing has looked at it since. A link to a file a package owns is
  that package's and is not listed, and in `/opt` a folder is one line.
  Inside a container nothing is looked for: what an image holds is the
  image's, and a container's list is its packages.
  On Windows it is a program installed for the whole machine that winget
  matched to none of its sources: `winget list` gives such a program an
  identifier of its own making and names no source for it, and the agent
  reads that. It is listed by the name Windows shows, as software of the
  kind `windows`. When winget could not search a source, or its listing
  names no source at all, nothing is marked, because then every program
  would look unknown.

A line is one update of one version and one reason, with how long it has
been pending and on how many devices, a count that leads to exactly
those. An update a policy will install once it has waited the days the
policy waits, or once somebody approves the policy's run, is covered and
not listed. The Dashboard page counts the devices that have something on
the page, and nothing when there are none.

The page lists what is pending, so it is only as whole as the scans: a
kind of update a device could not check is not here, and that device is
counted as one that could not check everything. The count on the
Dashboard page is of devices with a pending update on the page; a
program put there by hand is on nearly every machine and counts for
none. What is found by hand-put programs is proved on Debian, Ubuntu,
Alpine, Fedora, Rocky Linux, Amazon Linux 2, openSUSE Leap, Arch Linux
and OpenWrt, and on FreeBSD 15.0, where a scan listed a file put into
`/usr/local/bin` by hand and none of the files there that a package
owns.
On Windows a program installed for one person is looked at as that
person, signed in or not, and the page says whose it is. Not there yet:
an application from the Microsoft Store is not looked at.

### The agent's own program

A portal started with `--programs` hands out the program for each system,
and an agent asks it with each scan whether that is newer than itself. If it
is, the device has one more pending update, of the kind `patchbreech`, and a
job or a policy installs it as it does any other. So the portal is updated
first and its agents follow, by the same tags, windows and rollouts.

What was downloaded has to have the portal's sum, run on the machine and say
the version it was offered as before it takes the old program's place. The
agent finishes its job and hands over the result, and then goes on as the new
program. When that one has not reached the portal within ten minutes, or was
started three times without reaching it, the old program comes back, and the
update is held back for a day with that reason. An agent that was installed
from a package is left to its package. A Windows service is started again
within a minute; elsewhere the agent does not stop.

### Software that runs from a Git checkout

An administrator says in Git's own settings for the machine which checkouts
are kept up to date, and what runs once the files are new:

```sh
git config --system patchbreech./opt/app.follow main
git config --system patchbreech./opt/app.after 'systemctl restart app'
```

`follow` is a branch, or a line of version tags as for a container: `1.2`
goes from v1.2.0 to v1.2.3 and not to v1.3.0, and `any` takes every newer
version. A branch whose name looks like a version is written
`branch:1.2`. The remote is the one called `origin`.

A scan asks the remote and writes nothing. An update only ever goes forward:
a checkout with changes that are in no commit, or with commits its branch
does not have, is left as it is and listed with that reason. When what runs
afterward fails, the checkout goes back to where it was and it runs again.
Git runs as the account that owns the folder, without the repository's own
hooks.

### Programs from their maker's release page

A tool in `/usr/local/bin`, or an installer for Windows that winget does not
know, has nothing that says where its next version comes from. The **Vendor
releases** page, under Patches, is where you say it, once for each program:

- where the program is, and what makes it print its version;
- where the newest version is named: a repository on GitHub, whose newest
  release counts, or an address whose answer has the version in it. It can
  stay on a line, such as 1.36;
- what the file is called, with `{version}` and the machine's architecture
  filled in, and which file in it is the program when it is an archive
  (`.zip` or `.tar.gz`);
- how the file is checked: by the sum its maker published (SHA-256 or
  SHA-512), or on Windows by who signed it. Nothing is installed that
  cannot be checked;
- whether it is an installer that is run, or the program itself;
- what runs once it is in place, such as a restart of its service, and what
  proves that it works.

New versions are then listed as updates of the kind `vendor-release`, and
the same jobs and policies install them. The program that was there is kept
until the new one has said its version and the proof has succeeded, and is
put back when either fails. An installer cannot be taken back in this way.
A program that is defined is no longer on the Not covered page.

An agent runs what a definition names, so it takes them only when it was
started with `--allow-scripts`, and only an account that may run scripts
makes them.

### Restarting a machine with virtual machines on it

VMware Workstation does not shut its virtual machines down when the machine
restarts: they lose their power, with whatever they were writing. So before
a job restarts such a machine the agent shuts each running one down from
inside and waits, up to fifteen minutes. If one stays up, the machine is
not restarted, those that had stopped are started again, and the job says
which it was. The same is done for the virtual machines libvirt runs on
Linux. Hyper-V and Proxmox VE see to theirs themselves.

After the restart the agent starts the ones it had stopped, and no others.
On Windows it waits until the machine has been up for five minutes with no
update being worked on: Windows can restart a second time by itself to
finish an update, and a virtual machine that is starting by then would lose
its power after all. Until then they are also kept from starting with the
machine. When the updates ask for another restart, it is made in that time.

When a job or a policy covers both a machine and virtual machines on it, and
restarts, they share one restart. The virtual machines install their updates
first and are not restarted. The machine they run on begins once they are
done, installs its own, and is restarted once if it or one of them needs it.
If one of them does not finish cleanly the machine still installs its
updates and is not restarted, which the activity record says. The portal
knows what runs where by the addresses of the network cards, and a device's
page shows it. A job whose order of tags puts the machine before its virtual
machines keeps to that order, and each is then restarted for itself.

The portal itself may be on one of them. The job's result is then kept, and
delivered when the portal is back. VMware Tools have to run in a virtual
machine for it to be shut down from inside. One that runs in VirtualBox
cannot be shut down from here yet, and the machine is not restarted while
one runs.

### When a package has to be checked after it changes

Some updates install cleanly and break something all the same: one that
replaces a program you had put a newer version of in its place, or that
brings its own settings back. A **package check**, under Jobs, is for those.
It names a package, or a pattern for names, and a saved script that ends
with exit status 0 when all is as it should be. The script runs on a device
each time that package has become another version there, whatever changed
it: a job, a policy, the system's own updates or a person at the machine.
The portal sees that in the software the device reports, so a change made
outside patchbreech is checked after the device's next scan.

A second script can repair what does not hold. It runs when the first one
fails, and the first one then runs again. The Package checks page says where
each check holds, was repaired, or does not hold, the device's page shows
what the scripts said, and whoever asked to be told by mail when updating
needs attention is told of a check that does not hold. The agent has to have
been started with `--allow-scripts`.

### What is never to be installed

A policy has names of its own that it never installs. The **Held** page,
under Patches, is for a name that nothing is to install: no policy, no job
and no button. You give a name or a pattern such as `linux-image-*`, and
hold it on every device, on the devices with one tag, or on one device,
with a word on why if you like.

A name can also be held to the version of something else: an agent that must
not be newer than the server it reports to is held to that server's package,
or its container, on the device that runs it. The update is then installed
as far as the version over there and no further, and is let go by itself
once that device reports a newer one. Only the numbers of the two versions
are compared, and what cannot be compared is held. To have the server
updated first in the same run, give the job or the policy an order: tags,
first to last.

A held update stays in the device's list and on the Not covered page, with
the reason beside it, and is not counted as one that can be installed. It
is kept from coming in with something else as well. A hold takes effect at
once, for work that was queued before it too, and lasts until somebody
deletes it. It cannot go by a tag that a device has because of what is
pending there, since a hold changes that, and a tag that a hold goes by
cannot be deleted before the hold. What a hold does not stop is a person at
the machine, or a script you have a job run.

### Mail

The portal sends mail through a mail server you name on the Settings
page, under Mail: the server, its port, how the connection is protected,
the address mail is sent from, and the name to sign in with. The password
for that name is a secret, so it is given in a file when the portal
starts, as every secret is:

```sh
patchbreech portal --database-file /etc/patchbreech/database \
  --mail-password-file /etc/patchbreech/mail-password
```

A connection that carries the password is protected or it is not made.
"TLS from the first byte" is what a mail server offers on port 465;
"STARTTLS" is what it offers on port 587, and the portal gives up when a
server does not offer it, because someone in the middle could have taken
the offer out. Either way the server's certificate must be valid for its
name; for a server whose certificate comes from an authority of your own,
start the portal with `SSL_CERT_FILE` naming that authority's
certificate. "Nothing" is allowed only to a mail server on the same
machine as the portal.

"Send me a test message", at the foot of the Settings page, sends one to
your own account's address through the server as saved, and says what
the server answered. Mail is what a report set up with "Send me mail when
it is made" sends its owner, and what tells an account that asked for it
when updating stops somewhere (above). When a message cannot be sent the
report is made and kept all the same, and the Reports page says why no
mail went.

### Accounts and roles

The administrator token signs in as an admin and is how the first accounts
are made, under **Accounts**. After that each person signs in with their
own name and password, and the activity log records what each one did.

| Built-in role | May |
|---|---|
| viewer | Read everything but the logs, the settings and the accounts. |
| operator | Also send work to devices: check, install, run a saved script, restart, and make jobs and tags. |
| admin | Also write and delete scripts, add devices and end their access, read the logs, and manage settings, accounts and roles. |

Those three cannot be changed. Under **Roles** an administrator makes
others: a role is a name, a description and a level (no access, read, or
read and write) in each of seventeen areas, which are the ten an API key
takes (devices, installing, restarting, running saved scripts, jobs and
policies, the inventory, vulnerabilities, tags, the activity record, the
overview) and seven that only people have (reports, writing scripts, adding devices
and ending their access, the logs, settings, accounts and roles, and making
API keys of one's own). A page shows only what its reader may use, and a
form offers only what their role holds, saying in a line what was left out.
Nobody can make or change a role, or give an account one, that holds more
than their own. Deleting a role that accounts hold asks in the same step
which role they are given instead, and no change can leave the portal
without an account able to manage accounts and roles; the administrator
token remains the way in. A change to a role takes effect at each person's
next request, and their API keys narrow with it at once.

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

#### Single sign-on

People can sign in through your organization's identity providers instead
of typing a password here. A portal can have several, each speaking
OpenID Connect or SAML 2.0, and each is one more button on the sign-in
page. They are made on **Sign-in providers**, under Admin, which says of
each provider whether it can be used and gives the exact addresses to
hand the provider.

A provider that speaks **OpenID Connect** takes three steps:

1. **At the provider**, register the portal as a web application that
   signs people in with an authorization code. Its sign-in redirect
   address is the portal's own address followed by `/login/sso/<ID>/back`,
   where the ID is the short name you will give the provider here, such
   as `https://patchbreech.example.org/login/sso/okta/back`. The provider
   gives you a client ID and a client secret.
2. **Where the portal starts**, put the client secret in a file of its
   own, in a folder only the portal can read, and name the folder with
   `--sso-secrets`. A file is read at each sign-in and kept nowhere else,
   so a new secret takes no restart.
3. **On Sign-in providers**, add the provider: its ID, the name for its
   button, its issuer address exactly as the provider shows it, the
   client ID, and the name of the file that holds the secret.

A provider that speaks **SAML 2.0** takes two:

1. **At the provider**, add the portal as a SAML application. Its single
   sign-on address (the assertion consumer service) is the portal's
   address followed by `/login/sso/<ID>/acs`, and its audience (entity
   ID) is the portal's address followed by `/login/sso/<ID>/metadata`,
   which also serves the portal's own metadata for a provider that reads
   one. Set the name ID format to Persistent, with a value that never
   changes for a person, and have the assertion signed with RSA-SHA256.
2. **On Sign-in providers**, add the provider with the address of its
   metadata. The portal reads the provider's name, its sign-on address
   and its signing keys from there, and reads it again when the provider
   changes its key. A SAML provider needs no secret.

Each person then connects their own account once: they sign in with
their password, open **Your account** and press **Connect** beside the
provider, which takes them there and back. From then on that provider's
button signs them in. An account is tied to the provider's own lasting
identifier for the person (the `sub` of an ID token, the persistent name
of a SAML assertion) and never to an email address, because a provider
does not promise that an address is the person's own or that it stays
theirs; that is why nobody is connected for them. An account can be
connected to several providers.

The portal believes a provider only after checking its answer. For
OpenID Connect: the ID token's signature against the provider's
published keys (RS256), that it comes from the provider's issuer
address, is for this portal and nobody else, has not expired, and
answers the sign-in that this same browser began less than ten minutes
ago. For SAML: that the answer reports success, comes from the provider
its metadata names, is addressed to this portal and answers the request
this same browser began; that it holds exactly one assertion, signed
itself or held in a signed response (RSA with SHA-256), not expired and
made for this portal; and that the person is named in the persistent
format. The portal begins every sign-in itself: one begun at the
provider is refused. It asks a provider for nothing but who the person
is. When a sign-in is refused, the page says why, in words that say what
to change.

A person who signs in this way is not asked for the portal's own second
factor: the provider is where one is asked for. Passwords keep working
beside single sign-on, and the administrator token stays the way in when
a provider cannot be reached. Turning an account off here stops it
signing in every way; removing a person at a provider stops that button
and leaves their password, so turn the account off here as well.
Pointing a provider at another issuer or metadata address, or removing
it, ends every account's connection to it. Not there yet: accounts made
at a person's first sign-in, roles taken from a provider's groups, a
portal that takes no passwords at all, encrypted assertions, and signing
out at the provider.

OpenID Connect has been proved in a browser against two providers, with
an account connected and then signed in through each:

| Provider | Issuer address | What to know |
|----------|----------------|--------------|
| Okta | `https://<your org>.okta.com` | Register an OIDC web application with the grant Authorization Code, and assign it to the people who may sign in. A person Okta's own sign-in policy for the application turns away never reaches the portal: Okta shows them its own refusal. A policy that asks for a phishing-resistant method is met by Okta Verify on the computer that signs in, not by a phone. |
| Microsoft Entra ID | `https://login.microsoftonline.com/<tenant ID>/v2.0` | Register an application for this tenant only, with a redirect address of the kind Web, and make it a client secret; the client ID is the application (client) ID. The first time, Microsoft asks each person, or an administrator for everybody, to agree that the portal may see who they are. A client secret there ends on the day chosen when it was made: put the new one in its file. |

SAML 2.0 has been proved in a browser against a stand-in provider written
for the tests, which signs its answers as the standard says and also sends
every wrong answer the portal must refuse. It has not yet been tried
against a provider of somebody else's making.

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
target. Targets are scanned for apt, dnf, yum, zypper, pacman, apk, opkg
and pkg packages and for FreeBSD's base system; snap, flatpak and containers
need an agent on the machine itself.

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
| `--registries` | `REGISTRIES` | Container registries to mirror. Default `docker.io`, `ghcr.io`, `quay.io`, `registry.k8s.io`, `mcr.microsoft.com`, `gcr.io`; `none` turns the mirror off. |
| `--portal` | `PORTAL` | Address of the portal, the one private address the gateway will connect to. |

`GET /status` on the gateway's own address returns its counts as JSON:
requests served from the cache, files fetched and kept, bytes saved,
tunnels, refusals and the size of the cache, and the same for the registry
mirror under names starting `mirror_`.

**Container images.** The gateway is also a mirror for container
registries: the first machine to pull an image fetches its layers through
the gateway, and every machine after that gets them from the gateway. Set
Docker's `registry-mirrors` to `http://gateway.example:8481` (Docker mirrors
Docker Hub only), or give containerd a `hosts.toml` for each registry that
names the gateway with `capabilities = ["pull", "resolve"]`. Every layer and
manifest is kept by its digest and checked against it before it is kept and
again before it is served. A tag is still checked with the registry on every
pull and comes from the cache only when the registry says it is unchanged
or does not answer, and the log says which. A pull that carries a login of
its own is passed through and never kept. With `--allow`, list the
registries' download hosts too. Proved with Docker Hub and registry.k8s.io;
the other registries on the default list, and private images, are not yet.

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
- **On Windows:** the agent gives winget its gateway as winget's own
  `--proxy` argument, once an administrator has allowed that for the
  account the agent runs as (`winget settings --enable
  ProxyCommandLineOptions`, as that account); until then winget goes out
  directly and the agent's log says so once. The agent hands Windows Update
  the gateway too, to no effect: Windows 10, Windows Server 2016 and later ignore a proxy
  handed to an update session, as Microsoft documents, so point the
  machine's own proxy setting at the gateway. The log says that once too.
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
  checks, apt, and winget once it is allowed to (above). Container images
  are pulled by the engine and Windows Update uses the system's own proxy
  setting, so point those at the gateway separately. Agentless devices fetch from wherever they
  already do.

## What installing an update takes

Every pending update carries one of four marks, on the Patches page, on each
device's page and in the spreadsheet:

| Mark | Meaning |
|---|---|
| **routine** | Needs no restart and no person. |
| **restart** | Takes effect only after the machine restarts: a kernel, firmware and microcode, the C library, the init system, a base-system update, the cumulative updates of Windows. |
| **may need hands** | The kind of update that can leave a machine or a service broken or out of reach, so somebody should be there: the boot loader and what the machine starts from, the SSH server and the network and firewall it is reached through, a database engine, the container engine, a hypervisor or file server other machines lean on, and anything moving to a new major version. |
| **restart, may need hands** | Both: a Windows feature update, firmware and drivers from Windows Update, a kernel that is also a new major version. |

Point at a mark to read why. **The marks come from stated rules about what
an update is, not from a forecast of how it will go.** A rule can be wrong
about your machine: a calendar-versioned program going from 24 to 25 is
marked as a new major version, and a package the rules have never heard of
is marked routine. They are for planning what may go in unattended and what
somebody should be present for. The rules are one short table in
`cmd/patchbreech/impact.go`.

What you can do with them:

- **Filter** the Patches page and a device's page by mark, and tick every
  routine update in one go.
- **Tell a job** to install, among the updates it chose, only those that
  need no restart and no person, or only those that need no person. The rest
  stay pending, and the job's page lists each one it left and why. A device
  whose agent is too old to know about this installs nothing from such a
  job, which is the safe way for it to fail.
  A package manager installs what a package depends on, so a routine
  library could bring in the program a job meant to leave. The job therefore
  tries its choice first without changing anything (apt, dnf, zypper, apk,
  opkg and pkg can each be asked), and leaves whatever would bring with it an
  update the narrowing rules out; on Arch, where everything is installed
  together, it installs nothing of that kind while anything of that kind is
  ruled out. If the trial itself fails, nothing is installed.
- **Tag devices** by it: `updates-routine`, `updates-need-restart`,
  `updates-need-hands` and `updates-need-restart-and-hands` are made for you,
  and a tag of your own can use the same rule, so a job can be aimed at
  every device that has something needing a person, or kept away from them.

## Policies: patching by itself

A policy is a job that stands. On its schedule it installs what it is
allowed to on the devices it covers, and leaves the rest pending for you.

| A policy says | Meaning |
|---|---|
| Which devices | By name or by tag, with exceptions, worked out afresh at every run. |
| Which updates | The security fixes, everything, or updates whose names match a pattern; of some kinds or all. |
| Only what installing may take | Only the routine ones, or only those needing no person. See the section above. |
| How long to wait | Days an update must have been pending on a device before the policy installs it there. A release that turns out to be bad is usually withdrawn within days; waiting lets that happen somewhere else first. A newer version starts the wait again. |
| What never to install | Patterns for names, such as `postgresql*`. What is named is also kept from arriving as a dependency of something the policy does install. |
| Whether to ask first | When it is due the policy waits for somebody to approve the run, showing what it would install. Unanswered within its window, it does not run and asks again next time. |
| When, and how | A schedule and a window; all devices at once, one first, or one at a time; restart never, if needed, or always; scripts before and after. |

The **Policies** page lists each one with what it would install if it ran
this minute, worked out from every device's latest report, and a policy's
own page shows that device by device: what it would install, and what it
would leave and why. A run of a policy is a job's run, so it has the same
record, the same logs and the same safeguards, and can be watched, stopped
and read afterward in the same place.

A device whose agent is older than 0.26.0 installs nothing from a policy
that waits, excludes or narrows, which is the safe way for it to fail.

A good first policy: every night, on every device, the security fixes that
need no restart and no person, three days after they appear. That is what
the form starts with.

## Vulnerabilities: what the pending updates fix

A device's page says which updates are pending. The Vulnerabilities page
turns that round: every published vulnerability (CVE) that an update pending
somewhere fixes, how serious its publisher rates it, the updates that fix it
and the devices still waiting for them. It is the page to show when somebody
asks "are we exposed to this one, and where".

Nothing on it is guessed. Each kind of update is asked what its own
publisher states, and where a publisher says nothing, nothing is shown:

| Update type | Where what it fixes comes from | Rated |
|---|---|---|
| dnf | The advisories in the repositories the machine already uses | yes |
| zypper | The patches in the repositories the machine already uses | yes |
| apt | Each pending package's own changelog, between the installed version and the new one. A kernel, which arrives as new packages, is read from the changelog of what the update brings | no |
| apk | Alpine's published security database for the machine's release | no |
| pacman | Arch's security tracker: an update fixes what the tracker says the installed version is affected by and the new one is at or past the fix of | yes |
| pkg | FreeBSD's list of published problems: what the installed version is open to and the new one is not | no |
| Windows Update | What Windows Update itself says about an update, which it does for some updates and not for others | yes |

Changelogs come over the network, and a machine with many updates
pending has more of them than one check reads: a check reads for a minute
and leaves the rest for the next. An agent keeps what it has read in a file
beside its identity, for thirty days, so that restarting the agent or the
machine does not make its next report name fewer fixes than the one before.

So two things are not on the page, and it says so itself: a vulnerability
nobody has published a fix for, and what an update fixes when its publisher
does not say. A rating is the publisher's own word (critical, important,
moderate, low); a vulnerability nobody rated is shown as not rated, never as
low. Installing the updates is what clears the page.

## Security settings: what each scan checks

Every scan also checks the machine's security settings and reports each as
passed, failed, does not apply, or could not be checked, with what was found
and how to put a failure right. `patchbreech scan` prints them, an agent
reports them, and `--no-compliance` turns them off. A check that cannot be
sure says "could not be checked" and why; it never passes silently, and
without administrative rights that is what the checks needing them say.

The Security settings page shows what the devices' last scans found. Across
devices it counts every result, lists each check with the devices it failed
on and the devices that could not check it, the check failed on the most
devices first, and lists each device with its own counts, the one with the
most failures first. A device that reports none is named, not left out
silently. For one device it lists every check: what it expects and why, the
result, what was found or why it could not be checked, and how to put a
failure right. Both filter by result, by device and by words, without
scripts; everything downloads as a spreadsheet, one line for each result on
each device; and a device's own page counts its results and leads there.
The page belongs to the Inventory permission, so a role that does not read
the inventory neither sees it nor is told of it. It is in the API as
`GET /api/v2/security-settings`.

| System | Checks | What they cover |
|---|---|---|
| Linux | 56 | The SSH server's effective settings, accounts and passwords, the ownership and permissions of the files that guard them, kernel and network settings for IPv4 and IPv6, the firewall, time, automatic updates, auditing and mount options. |
| Windows | 46 | The firewall on every profile, Microsoft Defender, BitLocker, Secure Boot, User Account Control, accounts, password and lockout policy, Remote Desktop, SMB, remote management, logging and audit policy. |
| FreeBSD | 50 | SSH, accounts, file ownership, the security level and kernel settings, pf and ipfw, the nightly security run, pkg audit, time and mount options. |

The checks are patchbreech's own, each written from the system's own
documentation. They are not a published benchmark and passing them is not a
claim of compliance with one. Where it helps a reader, a check names the
NIST SP 800-53 control it relates to.

## Inventory: what you have, and what is on it

With each scan an agent also reports the machine itself and everything
installed on it. A device with no agent is read the same way over SSH by
the agent that looks after it.

| Inventory | What is in it |
|---|---|
| **Devices** | Who made it, its model and serial number, whether it is a guest and of what, its system and version, kernel, firmware, processor, cores, memory, each disk and its size, each network interface with its hardware address and its addresses, when it last started, and when it was first and last seen. |
| **Software** | Every installed package with its version: apt, rpm (dnf and zypper, with its epoch when it has one), apk, pacman, opkg, pkg, snap, flatpak, and on Windows every program in the list of installed programs. One line for each name, with the versions in use and the devices that have it, so a name with two versions in use stands out. |
| **Containers** | For every running container: its name, image, the system it is built on and every package in it, read the same way as the machine's own. Read only, as an unprivileged user, and a container with no shell is reported as such. An agent reports it with each scan and `patchbreech scan` prints it; `--no-inside` turns it off, and `--no-inside-updates` only the question what is out of date in there. The Containers page shows it. |

Both search as you type a name, a serial number or an address and press
Search, both download as a spreadsheet, and a device's own page shows its
hardware and links to its software. A device's software is kept in a table
of its own in the database, so thousands of packages on every device cost
the portal nothing until somebody looks.

What it reads is names, versions, sizes and addresses: no setting, no file
and no secret. Not in it yet: container images that are not running, and
software installed outside a package manager on Linux.

### Containers: what runs where, and what is inside

The Containers page lists every container that was running on a device when
it last reported: its name, its device, the image it runs from, the system
that image is built on with its version, how many packages are inside, and
when the agent last read it. A container that could not be read says so in
the same place, with the reason in words: no shell in it, a shell and no
package manager, or something that stopped the reading, such as the
container being paused. Opening a container shows its packages and their
versions.

It narrows by device, by system, to those that could not be read, and by a
piece of text, which is looked for in the names of containers, images,
systems and devices and then among the packages inside, so that searching
for a package's name finds the containers that hold it and shows the
version each has. It is read three hundred at a time. The spreadsheet has a line for each package
of each container, and one line for a container with none listed. A
device's own page says how many containers it runs and leads here.

It also says what is out of date inside. Once a day the agent makes a
second container of each image, which only waits, in the network of the one
that runs. There the package manager of the image's own system fetches its
lists and says what it has a newer version of, and so do pip, npm and gem
where the image has them, and the second container is removed. Nothing is written in the running one. A container's page
lists those packages, what each fixes, and what helps: the container's own
update when a newer image is there, or a new build of the image. Where the
lists cannot be fetched from the container's network, the page says that it
is not known. `--no-inside-updates` turns this off.

It is for whoever may read the inventory. A device appears here once its agent, 0.32.0 or later, has found a
container engine on it; proved with Docker, and with containers built on
Alpine and Ubuntu.

## The API

Everything the pages show, and the everyday things they do, are also there
as JSON under `/api/v2`, for a dashboard, a monitoring check, a script or a
ticket system. A program signs in with a key that a person makes on their
own account page; the key acts as that person, with their role and under
their name in the record, and can be revoked there. A key never does more
than its owner's role holds, and an account whose role may not make API
keys has none that work.

A key is given a level in each area of the portal: no access, read, or read
and write. What it was not given it can neither read nor do. The areas are
devices and their pending updates, installing, restarting, running saved
scripts, jobs and policies, the inventory, vulnerabilities, tags, the
activity record and the overview. A key is for every device, for those
carrying chosen tags, or for devices chosen by name, and sees and acts on
nothing else: other devices answer as if they did not exist. It ends in 7,
30, 60 or 90 days, on a day of your choosing, or never, and the account page
marks one that is close to its end. Its permissions cannot be changed after
it is made: make another and revoke the old one. It never does more than
its owner's role allows at the moment of each request, a refused request
says in a sentence which permission and level the key lacks, and
`GET /api/v2` tells a key what it holds. A key made before this model keeps
doing exactly what it could.

```sh
curl -s -H "Authorization: Bearer $KEY" https://portal.example/api/v2/overview
curl -s -H "Authorization: Bearer $KEY" -d '{"updates":"security","only":"routine"}' \
  https://portal.example/api/v2/devices/$ID/install
```

`docs/API.md` has every path, field and status. Accounts, settings, scripts
and deleting are not in the API: a person does those on a page.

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
Every kind of update in the table above is asked.

On Windows, install the agent with `patchbreech install agent` or the
installer package, which make it a service of the system account: Windows
Update refuses to download or install for a remote sign-in, and the agent
needs to come back after a restart.

## When something goes wrong: the logs

The portal, every agent and the gateway log the same way, so that whoever
runs patchbreech can find out what happened without reading its source.
**Logs are kept for thirty days unless you say otherwise**, and how long is
a setting in the portal.

| Where to look | What is there |
|---|---|
| **Activity** page | What people and jobs did: every change, every job started, every result a device sent back, with who did it. Searched by what, by who and by day, read a page at a time, and kept as long as the logs are. |
| A job's page | Each device's run, step by step, with the output of every script and installer. |
| **Logs** page (admins) | The portal's own log, newest first, a day at a time, with a filter by level, a search of the whole day and a download: requests, sign-ins that were refused and from where, devices enrolling, state that could not be saved. "Now" is the last 400 lines at every level, whatever level is being written out. |
| A device's page, "This device's own log", and from there every day kept | What that device's agent wrote, sent to the portal with each report at every level: each command it ran, how long it took and what a failed one printed. For a device with no agent, the commands its agent ran on it over SSH are in that agent's log, marked with the device's name. |
| Standard output | Everything at the chosen level, as `time=... level=... msg=... key=value`. A service manager or a container engine collects it: `journalctl -u patchbreech-agent`, `docker logs`. `patchbreech scan` is the exception: its standard output is the report alone, and what it logs goes to standard error. |
| A fault of the program itself | A program that ends in a fault of its own writes what it said to `<part>-fault.log` beside its daily files, as well as to standard error, and its next start says in the log that the last run ended that way. A fault inside one request does not end the portal: it is in the log as an error, with the request's name and the place in the program, and the person asking is shown that name. |
| Daily files | The same lines, one file a day, readable by their owner alone: `logs/portal-2026-10-07.log` in the portal's data folder, with each device's log beside it; `logs/agent-<day>.log` beside an agent's identity file; `logs/gateway-<day>.log` in the gateway's cache folder. |

**How long they are kept, and how much is written**, is set on the portal's
**Settings** page: thirty days by default, anything from one day to ten
years. It covers the portal's own log, each device's log held by the portal
and the activity record, and every agent takes the same number for its own
files the next time it asks for work. Shorten it and the older days are
deleted at once. The same page can turn every agent up to `debug` without
anyone visiting a machine.

Where there is no portal to ask, the same things are flags, the same for
`portal`, `agent` and `gateway`:

| Flag | Variable | Meaning |
|---|---|---|
| `--log-level` | `PATCHBREECH_LOG_LEVEL` | `debug`, `info` (the default), `warn` or `error`. At `debug` every command an agent runs and every request the portal answers is written out. |
| `--log-dir` | `PATCHBREECH_LOG_DIR` | The folder for the daily files, if not the one above. `off` writes none. |
| `--log-days` | `PATCHBREECH_LOG_DAYS` | Days to keep the files for. Default 30. The portal's setting takes its place for the portal and for every agent that reports to one. |

What is never in a log: tokens, secrets, passwords and the contents of
scripts. Anything that looks like a credential in a command line or a web
address is replaced with `[hidden]` before the line is kept or written.
The path of a request is logged; what was typed into a form is not.

A few first places to look:

| What you see | Where the answer is |
|---|---|
| A device says "stopped reporting" | That device's standard output or log file: `Report not delivered` says why (name not found, certificate not trusted, refused by the portal). |
| A job waits and nothing happens | The device's page: when it last asked for work. Then its log: `Could not ask the portal for work`. |
| A step failed | The job's page for the output; the device's own log for the exact command and what it printed. |
| An install failed | The job's page, in two places. Beside the update: what was found on the machine, how the install ended, and the end of what the installer printed, the package's own script included where the installer shows it. Under the step: the whole end of what the installer printed, once, with its lines of routine taken out. An update that says `Installed. Its install script reported an error` is installed; read what follows it. |
| The agent's log says a list held lines that could not be read | `The list of updates held lines that could not be read; what could be read is reported` names the kind, how many lines, how many updates were read, and the first few of the lines. What the device shows for that kind may be short of what is pending: run that kind's own listing on the machine and compare. The lines in the log are what to send with a report of the fault. |
| A kind of update shows nothing | The device's page says which scan did not finish; its log has `A kind of update could not be scanned` and the command that failed before it. |
| Nobody can sign in | The portal's log: `Sign-in refused`, with the name, the address and the reason. |
| A page says the portal could not answer, and names a request | The portal's log: search the day for that name. `A request ended in a fault of the program` says where. Every answer carries its request's name in the `X-Request-Id` header, and every request's line in the log has it as `id=`. |
| A service keeps restarting | `<part>-fault.log.before` beside its daily files: what the run before said as it ended. |
| A job on a device, seen from the device | The device's own log: `Starting job` and `Job ... finished` carry `job_id=`, which is the end of the job's address in the portal. |
| A machine behind the gateway cannot fetch | The gateway's log: every request has a line, and a refused one says why in `note=`. |

### When something stops in the middle

Machines lose power, services are restarted and disks fill up. What
patchbreech does in each case:

| What happens | What becomes of the work |
|---|---|
| The portal cannot be reached when an agent has finished a job | The agent keeps the result and sends it each time it asks for work, for a day. The result is also written beside the agent's identity (`<state file>.undelivered`, for its owner alone), so it is still sent after the agent or the machine has been restarted. |
| An agent is killed, or its machine loses power, in the middle of a job | The agent writes down the work it is handed before it begins (`<state file>.working`). At its next start it tells the portal that the job it was doing failed because the agent stopped, and that how far it had got is not known; a job it had not yet begun is said not to have been begun. A device that never comes back is given up on after the number of hours on the **Settings** page. |
| A device cannot keep its identity when it enrolls: a full disk, a folder it may not write to | It finds that out before it sends its token, says so, and the token is not used: it enrolls the device once the fault is mended. |
| The database is away, or restarts | Pages are still served from what the portal holds, every change is refused with `503` and when to come back, agents keep what they have and send it again, and the portal carries on by itself when the database answers. Nothing that was answered as saved is lost. When the database then holds exactly what the portal last knew it to hold, which a row the portal writes with every change proves, the portal carries on at once; when that cannot be proved it first reads everything back, which on a fleet of thousands takes a minute or more. |
| The database is slow for longer than the ten seconds one change may take | The change that was being saved is refused with `503` and when to come back, nothing of it is written, and the portal carries on as above: at once, if the database holds what it held. |
| The database's disk is full | The same, for the same reason: the portal cannot save. A database in that state still answers and can still be read, so the portal takes it for back, finds it still cannot save, and then leaves the database alone for six seconds, twelve, and so on to a minute between tries, saying in its log that the database answers and cannot be written to. |
| The disk under the log files is full | The program carries on. Log lines still go to standard output; the daily files, and so the **Logs** page, miss them. It says so on standard output once when that begins, with the reason, and once when the files are written to again. |
| The portal is killed | The next one started on the same database waits about a minute, to be sure the first is gone, and carries on with everything the first had answered as saved. |
| The disk under the gateway's cache is full | Every file is still delivered whole to the machine that asked for it. It cannot be kept, so the next request for it goes to the repository again, and the gateway's log says of each that it was delivered and could not be kept. |

## What the container updater does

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
  digest, an image built by hand, a container started from an image ID.
- Builds an image again that Compose built on the machine, when the image it
  is built on has moved. See "Images built on the machine".
- Has no third-party dependencies. It speaks to the Docker engine and to
  registries with the Go standard library alone, and negotiates the engine
  API version itself.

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

The image holds the binary, a certificate bundle and the program built
for each system in `/programs`, which a portal hands out, and nothing else. Its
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
| `--label-enable` | `LABEL_ENABLE` | Only touch containers labeled `enable=true`. |
| `--scope` | `SCOPE` | Only touch containers labeled with this scope. |
| `--include-stopped` | `INCLUDE_STOPPED` | Also update created and exited containers. |
| `--include-restarting` | `INCLUDE_RESTARTING` | Also update restarting containers. |
| `--stop-timeout` | `TIMEOUT` | Seconds to wait for a container to stop. Default 10. |
| `--preflight` | | Build, compare and discard the replacement of every selected container without starting it. Prints the names of any settings that would differ, never their values. Exit status 1 if any differ. |
| `--health-check` | | Exit 0 if a running patchbreech's scheduler is alive, 1 if not. |
| `--settle` | `SETTLE` | Seconds a new container without a health check must stay up before the old one is discarded. Default 10. |
| `--health-timeout` | `HEALTH_TIMEOUT` | Longest wait, in seconds, for a new container's health check. Default 300. |
| `--host` | `DOCKER_HOST` | Path of the Docker engine socket. This one variable is read as it is, without the prefix. |

Names given after the flags limit the run to those containers.

## Labels

Each label is named `patchbreech.<name>`.

The labels of Watchtower are read too, so a container keeps its treatment
without a change to its compose file: `com.centurylinklabs.watchtower.enable`,
`.monitor-only` and `.scope` mean what `patchbreech.enable`, `.monitor-only`
and `.scope` do, and where a container has both, patchbreech's own wins. A
container with Watchtower's `no-pull=true` or a command to run around an
update (`lifecycle.*`), which patchbreech does not do, is reported and not
updated until `patchbreech.enable=true` is on it.

| Label | Meaning |
|---|---|
| `enable=false` | Never touch this container. |
| `enable=true` | Touch this container when `--label-enable` is set. |
| `monitor-only=true` | Report an available update for this container but do not apply it. |
| `scope=<name>` | This container belongs to the instance started with `--scope <name>`, and to no other. |
| `follow=<line>` | Move this container from one version tag to the next, no further than the line: `1.30` for 1.30.1 to 1.30.2, `1` for 1.30.1 to 1.31.0, `any` for no limit. |

### Following version tags

A container started from `nginx:1.30.1` never has an update by its tag,
because that tag always names the same version. With the label
`patchbreech.follow` it moves to the newest tag of the line that is of the
same sort: with as many numbers and the same words after them, so that
`1.30.1-alpine` goes to `1.30.4-alpine` and never to `1.30.5-rc1`, and that
has an image for the machine. It never goes back.

Docker Compose goes by its file, and would take the container back to the
old tag. So the new tag is written there, into the `image:` of the service
or into the project's `.env` when the tag is a variable, once the new
container has stayed up or passed its health check. Nothing else in the
file changes. When the file cannot be changed, or says something other than
what runs, the update is listed with the reason and not done. If you run
patchbreech itself in a container, mount the folder of the compose file
into it at the same path, or it cannot be read. The next `docker compose up`
makes such a container once more, on the same new version.

### Images built on the machine

No registry has an image that was built on the machine, so what is followed
is the image it is built on: the one the last stage of its Dockerfile begins
from. When the registry has a newer one under that name, the container is
listed, and an update has Compose build its service on the newer one and
replaces the container as any other. When the build fails, nothing changes.
When the new container does not stay up or fails its health check, the old
one comes back and the image's name goes back to the image it had.

This takes Docker Compose on the machine, and the Compose file and the
Dockerfile where they were when the container was made. An image built by
hand, from nothing (`FROM scratch`) or on an image pinned by digest is
listed with that reason. A newer image that an earlier stage only compiles
with is not noticed.

### Databases

The data of a database belongs to one major version of it, and a newer one
started on it either refuses or changes it for good. So a container is
never taken across a major version of PostgreSQL, MySQL, MariaDB, MongoDB,
Redis, Valkey and others like them, whatever its label says, and not by a
moving tag such as `latest` either. The newer version is listed, with
the reason. For the first six this holds for an image built on theirs too;
others are known by the name of their image.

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

# Roles: making, changing and deleting them, and what each then may do:
sh tests/roles.sh /tmp/patchbreech

# Logging: what each log holds, what the portal shows, and that no secret is in any:
sh tests/logging.sh /tmp/patchbreech

# Settings: every value checked, in force at once, recorded, and handed to agents:
sh tests/settings.sh /tmp/patchbreech

# Mail: a test message and a report's mail to real mail servers in throwaway
# containers, protected, signed in, and never in the clear
# (needs a container engine and openssl):
sh tests/mail.sh /tmp/patchbreech

# What installing takes: the marks, the filters, the tags and the job setting:
sh tests/impact.sh /tmp/patchbreech

# Policies: what is refused, what one would do now, what a device is sent:
sh tests/policies.sh /tmp/patchbreech

# Inventory: devices as assets and their software, search and spreadsheets:
sh tests/inventory.sh /tmp/patchbreech

# Vulnerabilities: the page, its filters and spreadsheet, the overview and the API:
sh tests/vulnerabilities.sh /tmp/patchbreech

# Security settings: the page across devices and for one, its filters and
# spreadsheet, who may look, and this machine's own results from a real scan:
sh tests/security-settings.sh /tmp/patchbreech

# Containers: a real scan of four throwaway containers, the page, its filters
# and its spreadsheet (needs a container engine):
sh tests/containers.sh /tmp/patchbreech
sh tests/tags.sh /tmp/patchbreech
sh tests/rebuild.sh /tmp/patchbreech   # needs Docker Compose too
sh tests/inside-updates.sh /tmp/patchbreech   # what is out of date inside images
sh tests/self.sh /tmp/patchbreech   # an agent updated from its own portal, needs sudo
sh tests/two.sh /tmp/patchbreech   # limits, order, package checks, vendor releases, Git

# What needs a real browser, such as placing a profile picture or signing
# in through a stand-in identity provider on another site, on another
# machine's loopback address through an SSH tunnel:
sh tools/browser-test.sh you@a-test-machine ~/.ssh/key /path/to/python-with-playwright

# The API: keys, what each role's key may read and do, and what never comes back:
sh tests/api.sh /tmp/patchbreech

# The gateway: caching, refusals and an agent reaching a portal through it:
sh tests/gateway.sh /tmp/patchbreech

# The gateway's registry mirror: real images pulled through it, twice:
sh tests/mirror.sh /tmp/patchbreech

# Every test that starts a portal needs a PostgreSQL server it may make
# databases on, named in PATCHBREECH_TEST_DATABASE (tests/database.sh says how).

# The store: one portal to a database, a folder of files read in, the database
# gone under load and back, a backup restored, a portal killed outright:
sh tests/storage.sh /tmp/patchbreech

# The database's server: TLS, stopped under load, and cut off for a minute
# (needs a container engine, and sudo for the last part):
sh tests/dbserver.sh /tmp/patchbreech

# Speed: every page and API answer against a time limit, with 200 devices:
sh tests/speed.sh /tmp/patchbreech

# What a fleet costs: memory, database, every page's time and the start,
# measured with as many made-up devices as you say (2000 unless you do):
sh tests/scale.sh /tmp/patchbreech 5000

# The PostgreSQL client, against real servers in throwaway containers
# (build the test program first: go test -c -o patchbreech.test ./cmd/patchbreech):
sh tests/postgres.sh patchbreech.test

# Roll-out: which device is given work, which is held back, and what
# happens to the rest when one fails:
sh tests/rollout.sh /tmp/patchbreech

# Reports, End of support and Software rules: made on a schedule, kept,
# handed out, and who may:
sh tests/reports.sh /tmp/patchbreech

# What a job records when a package's install script fails, with real apt
# (on a throwaway Debian or Ubuntu machine, as a user who may use sudo):
sh tests/outcome.sh /tmp/patchbreech

# The same question for each kind of package manager, through a real agent
# and a portal that is somewhere else (on a throwaway machine, as root; the
# script's header says what PB, URL, TOKEN and JAR are):
sh tests/outcome-kinds.sh apt    # or dnf, zypper, apk, pkg, pacman

# A portal handing out its own program, and one line installing an agent
# from it (on a throwaway machine kept by systemd, OpenRC or FreeBSD's rc.d):
sh tests/handout.sh /tmp/patchbreech systemd

# "patchbreech install gateway" as a service that is made, started, brought
# back after it is killed, and gone after "uninstall" (the same machines):
sh tests/install-service.sh /tmp/patchbreech systemd

# The Linux package of the agent, which tools/packages.sh builds: installed,
# replaced by a newer one, removed (on a throwaway machine with systemd):
sh tests/package.sh /tmp/patchbreech deb <package> <newer package>

# The repository of those packages, which tools/repository.sh makes: plain,
# signed, and with a changed index or package refused:
sh tests/repository.sh deb <package> <newer package>

# Each Linux family: a real update installed on a throwaway old machine.
# Needs a statically linked binary (CGO_ENABLED=0 go build ...):
sh tests/families.sh /tmp/patchbreech
```

## Where things are

| Path | What it holds |
|---|---|
| `cmd/patchbreech/` | The program: one package, one binary. |
| `cmd/patchbreech/main.go` | The subcommands, settings and logging, and the standalone updater's schedule. |
| `cmd/patchbreech/update*.go` | Finding and applying updates. `update.go` is the common part; there is one file for each update type (`update_apt.go`, `update_dnf.go`, and so on), and `update_containers*.go` holds the container updater with its engine and registry clients. `update_confirm.go` looks at the machine after a failed install, `update_notwhole.go` finds packages whose installation did not finish, `update_unread.go` counts the lines of a list a reader did not know, and `update_blocked.go` holds every reason an update is not offered. |
| `cmd/patchbreech/install_words.go` | What a failed install printed, cleaned of progress lines and of anything that looks like a secret, and made into the reason shown beside an update. |
| `cmd/patchbreech/scan.go` | The report of what is pending on a machine. |
| `cmd/patchbreech/agent*.go` | The agent: talking to the portal, carrying out work, and looking after devices that cannot run one. |
| `cmd/patchbreech/portal*.go`, `cmd/patchbreech/web/` | The portal: its state and API, jobs and tags, and its pages, templates and stylesheet. |
| `cmd/patchbreech/gateway.go`, `gateway_mirror.go` | The gateway, and its mirror for container registries. |
| `cmd/patchbreech/compliance*.go` | The security settings a scan checks: one table of checks, the script that gathers the facts, and what reads them. |
| `cmd/patchbreech/life*.go`, `portal_support.go`, `portal_rules.go` | End-of-support dates for systems, which the End of support page shows for every device, and rules about software, which the Software rules page keeps and checks. |
| `cmd/patchbreech/portal_numbers.go`, `portal_dash*.go` | The numbers the portal keeps of each day, and the Dashboard page that is drawn from them. |
| `cmd/patchbreech/pg*.go`, `portal_pg*.go`, `migrations/` | A PostgreSQL client on the standard library, the portal's store that uses it, and the database's tables. |
| `cmd/patchbreech/cron.go` | Schedules. |
| `docs/` | The design, the list of what is done and planned, and the guides to installing, the API and backups. |
| `tests/` | End-to-end tests, most of them a shell script that takes the built binary, with what they share beside them. |
| `tools/` | The scripts that build the Windows installer and the Linux packages, the tests that drive a real browser, and the scripts that make the images in `assets/`: the banner and icon, and the tour (`demo.sh`, then `readme-shots.py`, then `make-tour.py`). |
| `assets/` | The banner, the icon and the pictures of the portal. |

## License

patchbreech is free software under the MIT License (`LICENSE`).
