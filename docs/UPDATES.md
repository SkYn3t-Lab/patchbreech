# Finding and installing updates

This manual explains which kinds of updates patchbreech installs and how, what to
expect when you install them, how to automate it, and where to look when something
goes wrong.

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
| openwrt | OpenWrt | The release of OpenWrt itself, by the list OpenWrt publishes at `downloads.openwrt.org/.versions.json`, which the machine fetches: the newest of its own series first, then the stable release. From 24.10 on it is installed from an agent on another machine: see "A new release on an OpenWrt router". A snapshot is measured against nothing; a list that cannot be fetched is "could not be checked". |
| vendor-release | every system | Programs that come as a file on their maker's release page, each defined once on the portal: see "Programs from their maker's release page". |
| patchbreech | an agent's machine | The agent's own program, from the portal it reports to: see "The agent's own program". |
| git | every system | Checkouts of a Git repository that follow a branch or version tags: see "Software that runs from a Git checkout". |
| container-packages | where Docker runs | The packages inside a running container, updated in place by its own system's package manager, after which it is started again. A job or a policy does it only when it names this kind, and what it changed is gone when the container is made again. |
| fwupd | Linux | Firmware of the machine and its devices, where fwupd is installed and the maker publishes it. A job or a policy installs it only when it names this kind. Not yet proved on real hardware. |
| dell-update | Windows on Dell machines | Firmware and drivers, where Dell Command \| Update is installed, by type and only by a job or a policy that names this kind. |
| hp-update | Windows on HP business machines | Firmware, drivers and HP's own programs, through HP Image Assistant: see "Firmware and drivers of HP and Lenovo machines". Not proved on a real machine. |
| lenovo-update | Windows on Lenovo machines | Firmware, drivers and Lenovo's own programs, through Lenovo's PowerShell module: see the same part. Not proved on a real machine. |
| pkg | FreeBSD | The applications, and from FreeBSD 15 the base system too. |
| freebsd-update | FreeBSD before 15 | The base system, as one update with its patch level. |
| snap, flatpak | Linux | Scan and install. |
| Windows Update | Windows | Updates of Windows and of Microsoft's programs that are neither drivers nor optional: scan with security marking, install, restart-needed detection. |
| windows-driver | Windows | Drivers that Windows Update offers. |
| windows-optional | Windows | Updates that Windows Update marks as optional, such as preview updates. A driver that is also optional counts as a driver. |
| chocolatey | Windows with Chocolatey | Packages of Chocolatey, installed for the whole machine. A package pinned with `choco pin` is shown as held back and left alone. Chocolatey is run only from its default folder, `%ProgramData%\chocolatey`, and only when that folder belongs to the Administrators group. Not yet proved on a real machine. |
| scoop | Windows with Scoop | Apps each person has installed with Scoop. An agent that runs as the system account runs each person's Scoop as that person, never with the system account's rights. An app held with `scoop hold` is left alone. Apps installed for everybody (`scoop install -g`) are listed but not updated: run `scoop update <app> -g` in an administrator's PowerShell. Not yet proved on a real machine. |
| pipx, uv, npm, cargo, go, gem, rustup, pip | Linux, macOS, FreeBSD | Programs a language's own tool installed; see "Programs installed with language tools" below. Not yet proved on a real machine. |
| clamav-signatures | Where ClamAV's `freshclam` is | ClamAV's virus database, offered for renewal when it is more than two days old. Not yet proved on a real machine. |
| suricata-rules | Where `suricata-update` is | Suricata's rules, offered for renewal when they are more than two days old; a running Suricata is told to read them again. Not yet proved on a real machine. |
| office | Windows with Microsoft 365 Apps | Microsoft Office installed by Click-to-Run: see "Microsoft Office". Not yet proved on a real machine. |
| appimage | Linux | AppImage programs: see "AppImages". Not yet proved on a real machine. |
| nix, guix | Linux and macOS with Nix, Linux with Guix | Packages a person (or the machine) installed with Nix or Guix on another system: see "Nix and Guix". Not yet proved on a real machine. |
| editor-extensions | Linux, macOS, FreeBSD | Extensions of Visual Studio Code and editors built from it: see "Editor extensions". Not yet proved on a real machine. |
| lockfile | where `--lockfiles` names folders | Libraries in projects' lockfiles that have a known vulnerability, reported and never changed: see [Lockfiles of projects](VULNERABILITIES-AND-INVENTORY.md#lockfiles-of-projects). |
| winget | Windows | Applications. Where winget cannot start as the agent runs it, as on Windows Server, the agent asks through Microsoft's `Microsoft.WinGet.Client` module under PowerShell 7, and says what to install when either is missing. From the system account it installs for the whole machine, and counts an update as installed only when the package is at that version afterward. An update winget lists and does not offer is shown as held back, with the reason. |
| winget-user | Windows | Programs installed for one person, which winget does not list for the system account: OneDrive is one. An agent that runs as the system account asks winget as each person who has a profile on the machine, and installs as them, without their password and without administrative rights. Nobody has to be signed in or asked to. A packaged application (MSIX), such as Outlook or Windows Terminal, has its new version installed for the machine at once, and an account that is signed out moves to it while its person signs in, with nothing left to download. An account of a domain works the same way as long as a controller of the domain answers; while none does, what was found for that person before stays listed. |
| msstore | Windows | Programs of the Microsoft Store, for the whole machine and with nobody signed in. What is newer is read from the Store's public catalog, in the order of the catalog's rank, and the Store installs each program a job names. A program everybody on the machine gets is installed for everybody. One that only somebody has stays theirs: its new files are put on the machine, and their account moves to them as they sign in, or at once when they are signed in. A version the Store does not give this machine is not listed again, and an error of the Store is shown in its own words. |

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

## Programs installed with language tools

A program that a person installed for themselves is listed with their name, for
example `black (alice)`, and is updated by running that person's tool as that
person, never as root inside their home folder. Windows is not covered yet.

| Kind | Where it looks | Notes |
|---|---|---|
| pipx | a person's pipx environments | A program pinned with `pipx pin` is shown as held back. |
| uv | tools from `uv tool install` | |
| npm | `/usr/local`, and a person's `~/.npm-global` or `~/.local` | Packages under `/usr/lib` belong to the system's package manager. Versions kept by nvm are not looked at. |
| cargo | a person's `~/.cargo` | Only crates from the registry, not those installed from Git or from a folder. |
| go | a person's `$HOME/go/bin` | Go has no uninstall command. |
| gem | a person's own gem folder | The system's gems are left to the system. |
| rustup | a person's toolchains and rustup itself | |
| pip | `pip install --user`, and a Python under `/usr/local` | A Python that carries the file `EXTERNALLY-MANAGED` (PEP 668) is not changed: the update is shown as held back, with the reason. |

A job cannot yet install or uninstall one of these by name; it installs the
updates that are pending. Windows Update offers Microsoft Defender's security
intelligence, so there is no separate kind for it.

## AppImages

An AppImage is a program in a single file. patchbreech looks for files ending in
`.AppImage` in `/opt` (and one folder below it), `/usr/local/bin`, and each
person's `Applications`, `AppImages`, `.local/bin` and `bin` folders. All of them
are listed as software. An update is found only for a file that says where its
newest version is published (its "update information", which covers a plain
address or a GitHub release). The whole new file is downloaded and checked
against the published checksum before it takes the old file's place. The old file
stays beside it as `name.AppImage.previous`, and a rollback puts it back.

## Nix and Guix

These are looked at only where they are added to another system, not on NixOS or
Guix System. Each person's profile, and Nix's profile for the whole machine, is
listed. A rollback undoes the last change to the whole profile.

For Nix, a profile made with `nix profile` is checked by asking each package's
flake what it would build now. A profile made with `nix-env` is compared with the
channels as they were last updated, so update the channels (the `nix-channel`
command of Nix) to see newer versions. For Guix, newer versions are those the person's last `guix pull` knows
about; patchbreech does not run `guix pull`.

## Editor extensions

Extensions are listed per person and editor, for example
`ms-python.python (alice, VSCodium)`, and are changed with the editor's own
command. Newer versions are reported only for VSCodium, which takes its
extensions from the public Open VSX registry. Microsoft does not publish a way to
ask its marketplace for the newest version, so for Visual Studio Code itself the
extensions are listed (and can be installed or removed) but no update is
reported; Visual Studio Code updates its own extensions.

Plugins of JetBrains' editors are not looked after. Their command line can only
install a plugin, and has no documented way to list what is installed or what is
newer.

## Microsoft Office

For Office installed by Click-to-Run (Microsoft 365 Apps), patchbreech reads the
installed version and update channel, and compares them with Microsoft's public
table of releases for the Current, Monthly Enterprise and Semi-Annual Enterprise
channels. Other channels are reported as "could not be checked". Installing the
update starts Office's own updater with nobody at the screen. Office programs
that are open are never closed, because that would lose unsaved work: close them,
or install the update when nobody is working, or the job reports that the version
did not change.

## Drivers and optional updates of Windows

Windows Update offers three sorts of update, and each is its own kind, so that
a job or a policy can take security updates without taking drivers. A job that
names no kind takes all three, as before. **A job or policy that names
`windows-update` no longer installs drivers or optional updates**: tick
`windows-driver` or `windows-optional` as well if you want them. The same goes
for a single driver chosen by name in a job made before this change, and for a
name excluded or held under `windows-update`.

## Firmware and drivers of HP and Lenovo machines

Both were written from the makers' documents, without a machine of theirs to
try them on. If you have one, start with a machine you can do without, and
tell us how it went.

Neither tool comes with Windows, and patchbreech does not install it. Put it
on the machine once, as an administrator:

- **HP**: download HP Image Assistant from HP and unpack it to
  `C:\Program Files\HPImageAssistant`. It works on HP's business machines.
  The folder matters: the agent has every right on the machine, so it starts
  this tool only from the folder of installed programs, which ordinary
  people cannot write to. A copy in `C:\SWSetup` or `C:\HPIA` is not used.
- **Lenovo**: `Install-Module -Name Lenovo.Client.Update -Scope AllUsers`, in
  Windows PowerShell. One installed for a single person is not used, for the
  same reason.

The next scan lists what the maker has for that machine, one update at a
time. As with all firmware, a job or a policy has to name the kind,
`hp-update` or `lenovo-update`, to install any of it, and then only what it
chose is installed.

What is not started, and says why in the job:

- an update whose maker says that its installer needs somebody at the
  machine;
- on Lenovo machines, an update whose installer restarts the machine by
  itself, which most firmware there does, unless the job may restart the
  machine. Such a job installs it last. A second one waits for the next job;
- on Lenovo machines, an update whose installer turns the machine off.

## A new release on an OpenWrt router

Packages and the release are two things on OpenWrt. A release is installed by
writing a new image of the whole system over the old one, so it is done from
another machine: an agent there looks after the router over SSH
(docs/PORTAL.md, "Devices that cannot run an agent"), with `"allow_reboot": true` for
it in the targets file and `--allow-reboot` on the agent.

A job or a policy has to name the kind `openwrt`, and has to be one that may
restart the device. It then:

1. puts OpenWrt's own upgrade tool, `owut`, on the router if it is not there;
2. has OpenWrt's server build an image for exactly that router with every
   package that is installed on it, and has the tool check it. If that fails,
   nothing has been changed. The packages are those of the new release, and a
   few of them can carry a lower number than the ones they replace;
3. saves a copy of the router's settings beside the agent's state file, in
   `openwrt-settings`, for the agent's own account alone. **It holds the
   router's passwords.** Nothing deletes it;
4. writes the image. Everything behind the router is offline for some minutes;
5. waits up to twenty minutes until the router answers and says that it runs
   the new release, and only then calls it installed.

The router keeps its settings and packages. Files put on it by hand elsewhere
than in its settings are gone, as OpenWrt's own documents say. The step to
the next series, such as from 24.10 to 25.12, is offered once the newest of
the router's own series is on it. Try it first on a router you can reach with
a cable, and know how that model is brought back when it does not start.

The agent has to reach the router and stay up while the router is away, and
the router's own internet has to work, because it fetches the image itself.

## Devices that are only reported on

The kind `appliance` is the release of a device that cannot run an agent and
is asked over SSH: network gear, storage servers, VMware ESXi, AIX and HP-UX.
It is reported and never installed. A newer release is named only for MikroTik
RouterOS (from the router's own check) and VMware ESXi (from a dry run against
a depot you name); for the others the device's page says that nobody can say
what is newer. Windows machines reached over WinRM show Windows Update's
pending updates, held back. How to set both up:
[PORTAL.md](PORTAL.md#devices-that-are-only-reported-on).

## Uninstalling and rolling back

Besides installing updates, a job can install software by its name, uninstall
it, or put an earlier version back. What works for which source, and what a
job never touches, is in
[the portal's manual](PORTAL.md#installing-uninstalling-and-rolling-back-software).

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
`internal/model/impact.go`.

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
