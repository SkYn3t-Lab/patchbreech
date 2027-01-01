<p align="center">
  <img src="assets/banner.png" alt="patchbreech: an old gray fox in spectacles and a patched coat, mending things at a workbench by lamplight, a bobbin in one paw and a threaded needle in the other" width="100%">
</p>

<p align="center">
  <b>Every update on every computer: your own, or all of your company's.</b><br>
  The aim: every operating system and every kind of update. It comes in two editions: one for home, and one for companies.
</p>

<table>
  <tr><th></th><th width="43%">patchbreech Personal</th><th width="43%">patchbreech Managed</th></tr>
  <tr><td><b>Who it's for</b></td>
    <td>You, at home. Install it on each of your computers.</td>
    <td>Companies and IT teams that look after many computers and servers.</td></tr>
  <tr><td><b>What it does</b></td>
    <td>Shows every update waiting on that computer, and installs the ones you pick, or all of them on a schedule. It can also uninstall programs.</td>
    <td>Shows the updates waiting on all of your machines on one website, which you run yourself. You install them from there, right away or on a schedule.</td></tr>
  <tr><td><b>What it costs</b></td>
    <td>Nothing.</td>
    <td>Nothing for up to 25 machines. Larger companies need <a href="#license">a license</a>.</td></tr>
  <tr><td><b>What you need</b></td>
    <td>Just the computer. No server, no account.</td>
    <td>A server for the website, and a PostgreSQL database. Each machine also gets a small program, called the agent, that installs the updates.</td></tr>
  <tr><td><b>How to install it</b></td>
    <td><b>Windows:</b> download <code>patchbreech-personal-&lt;version&gt;.msi</code> and double-click it.<br>
      <b>Linux:</b> install the <code>patchbreech-personal</code> .deb or .rpm package.<br>
      <b>Mac:</b> open <code>patchbreech-personal-&lt;version&gt;.pkg</code>. macOS warns you the first time: <a href="docs/INSTALL.md#patchbreech-personal-on-a-mac">what to press</a>.</td>
    <td>Set up the website first. Its <i>Add a device</i> page then gives you a command to run on each machine.</td></tr>
  <tr><td></td>
    <td><b><a href="https://github.com/SkYn3t-Lab/patchbreech/releases/latest">Download Personal</a></b><br><a href="docs/HOME.md">Read the manual</a></td>
    <td><b><a href="#managed">Set up Managed</a></b><br><a href="docs/INSTALL.md">Read the manual</a></td></tr>
</table>

<p align="center">
  <img alt="Written in Go" src="https://img.shields.io/badge/written%20in-Go-00ADD8">
  <img alt="Third-party code: none" src="https://img.shields.io/badge/third--party%20code-none-2ea44f">
  <img alt="The portal needs PostgreSQL" src="https://img.shields.io/badge/portal%20needs-PostgreSQL-336791">
  <img alt="License: free at home and for up to 25 machines" src="https://img.shields.io/badge/license-free_up_to_25_machines-blue">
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
Tested by installing real updates on 45 real operating system releases, from Red Hat Enterprise Linux and Windows 11 to FreeBSD and OpenWrt.</i></p>

Most computers have more than one thing to keep up to date: the operating
system, the programs you installed, and perhaps containers. Each of them usually
has its own updater. patchbreech finds the updates for all of them, lists them
in one place and installs the ones you choose.

<p align="center"><b>Working today: 51 kinds of update, each tested by installing real ones &middot; <a href="#the-aim-what-works-today-and-what-is-planned">what is planned</a></b></p>

## What Personal does

- **Shows what is out of date** on the computer, and which updates fix security
  problems.
- **Installs updates for you**: all of them, only the security updates, or the
  ones you tick. You can do it by hand or set the days and the time.
- **Stays out of your way.** On Windows, scheduled updates wait while you are
  playing a full-screen game or are on a call.
- **Uninstalls programs** you no longer want. On Windows it can also put a
  program back to its earlier version if an update caused trouble.

## What Managed does

The website is called the *portal*, and a machine it looks after is called a
*device*.

**Updates**

- **See every waiting update on one page**: which devices need it, whether it
  fixes a security problem, and, if it can't be installed, why not.
- **Install what you choose**: one update, the security fixes or everything. Do it
  now, at a set time or on a schedule, on the devices you pick or on a whole
  group of them.
- **Know what to expect first.** Each update is marked if it will need a
  restart, or if it may need somebody at the machine.
- **Automate it with rules.** For example: install security fixes every Monday
  night, but only once they have been out for three days, and ask me first.
- **Try one device before the rest.** The others get the update only if the first
  one succeeds. On many devices you can go on in steps, with a wait between them.
- **Install or uninstall a program on many devices at once**, or go back to its
  earlier version, on devices that allow it.
- **Trust the result.** After installing, patchbreech checks the device again. An
  update that is still waiting is reported as failed, even if its installer said
  it worked.
- **Containers go back to the old version** if the new one doesn't start properly.

**Security and inventory**

- **See your known vulnerabilities**: which ones your waiting updates fix, how
  serious they are, whether attackers already use them, and how likely an attack
  is. Set a deadline for each level and see what is overdue. On Debian and Ubuntu
  you also see the ones that nobody has fixed yet.
- **See what you have**: every device with its hardware and system, every
  installed program, and what is inside your running containers.
- **Find systems that no longer get security updates**, and software you don't
  allow or that is missing.
- **Follow your progress** with charts of the last month, quarter or year.

**Running it**

- **Works the same for ten devices or ten thousand.** Long lists can be searched
  and filtered, and downloaded as spreadsheets, also on a schedule.
- **Everybody has an account of their own**, with a role that says what they may
  see and do. You can require a second sign-in step, or let people sign in with
  your company's accounts (OpenID Connect or SAML 2.0). An activity log records
  who did what.
- **Tells you when something needs you**: a message in Slack, Mattermost or
  Microsoft Teams when a job has finished, needs approval, or a critical update is
  waiting.
- **Works with your other tools**: an API, metrics for Prometheus, logs for your
  SIEM, and settings you can keep in a file and apply with Ansible or Terraform.
- **Reaches devices that can't run the agent**, such as routers, by signing in to
  them over SSH from a machine that can.
- **Reaches machines without internet access** through a *gateway*, a small server
  that downloads the updates once and passes them on.

Both editions are one program without any third-party code. Only the portal needs
something else: a PostgreSQL server (tested with versions 14 and 18).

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

### patchbreech Personal

The large window shows each installed program as one patch of a quilt. A colored
patch has an update waiting, and the color shows how serious it is. The bigger the
patch, the more of the computer the program can affect. The small window opens
when you click the patchbreech icon next to the clock.

<p align="center">
  <img src="assets/screens/home.png" alt="The full window of patchbreech on one computer: a quilt of the installed programs, seven of them loose and colored because an update waits, beside the list of those updates and the button that installs them all" width="74%">
  <img src="assets/screens/home-small.png" alt="The small window: the fox in a ring of stitches, seven updates available, three of them security updates, and the button that installs them all" width="22%">
</p>

The pictures are of made-up devices: `sh tools/demo.sh` starts a portal filled
with them, to look around in before any machine of yours is involved.

## Getting started

Everything you download is on the
[releases page](https://github.com/SkYn3t-Lab/patchbreech/releases). Install only
one edition on a computer. With both, two programs would try to install the same
updates, so the second one refuses to install.

### Personal

| Your computer | What to do |
|---|---|
| Windows | Double-click `patchbreech-personal-<version>.msi`. |
| Ubuntu, Debian and similar | `sudo apt install ./patchbreech-personal_<version>_amd64.deb` |
| Fedora, Red Hat and similar | `sudo dnf install ./patchbreech-personal-<version>-1.x86_64.rpm` |
| Anything else | Download the program for your system and run `sudo ./patchbreech install home`. |

When it opens for the first time, it asks how you want updates installed. It
installs nothing until you have answered.

**Windows may warn you about the download.** The program doesn't have a
publisher's signature yet, so Windows doesn't recognize it, and Microsoft Defender
may remove it. [The manual](docs/HOME.md) explains what to do.

### Managed

**1. Prepare a database.** Create an empty PostgreSQL database, and save its
address in a file, here `/etc/patchbreech/database`. The address looks like this:
`postgres://user:password@host:5432/name?sslmode=verify-full`

**2. Start the portal** on your server:

```sh
./patchbreech portal --listen 127.0.0.1:8480 --data /var/lib/patchbreech-portal \
  --database-file /etc/patchbreech/database
```

**3. Sign in.** The portal writes an administrator token, which works like a password, to
the file `admin-token` in its data folder. Open the portal in your browser and sign
in with it.

**4. Add your machines.** Choose *Add a device*, and run the command it shows you on
each machine. It looks like this:

```sh
echo <token> | patchbreech install agent --portal https://portal.example --enroll-file -
```

To add many machines at once, use the agent's installer packages:
`patchbreech-agent-<version>.msi` for Windows, and the `patchbreech` .deb and .rpm
for Linux. [The installation manual](docs/INSTALL.md) shows how.

To build the program yourself, run `go build ./cmd/patchbreech`.

## Documentation

| Document | What is in it |
|---|---|
| [patchbreech Personal](docs/HOME.md) | Installing and using Personal, its commands, and connecting an AI assistant to it |
| [Installing Managed](docs/INSTALL.md) | Setting up the portal, the agent and the gateway, on one machine or on many |
| [Using the portal](docs/PORTAL.md) | What each page does, accounts and roles, passwords, mail, and devices without an agent |
| [How updates are found and installed](docs/UPDATES.md) | Each kind of update, automatic rules, and the logs |
| [Vulnerabilities and inventory](docs/VULNERABILITIES-AND-INVENTORY.md) | What patchbreech finds out about a device besides its updates |
| [Containers](docs/CONTAINERS.md) | How containers are updated, and using patchbreech for containers alone |
| [The API](docs/API.md) | Controlling a portal from your own programs or from the command line ([OpenAPI file](docs/openapi.json)) |
| [AI assistants](docs/MCP.md) | Letting an AI assistant work with a portal (Model Context Protocol) |
| [Backups](docs/BACKUP.md) | Backing up, restoring and moving a portal |
| [Security standards](docs/STANDARDS.md) | How patchbreech meets the OWASP and NIST recommendations, and where it doesn't yet |
| [Features](docs/FEATURES.md) | Every feature, whether it is finished, and how it was tested |
| [Architecture](docs/ARCHITECTURE.md) | How patchbreech is built, and why |
| [Tests](docs/TESTS.md) | What is tested, and how to run the tests |
| [Security policy](SECURITY.md) | How to report a security problem in patchbreech |

## The aim, what works today, and what is planned

**The aim is every operating system and every kind of update**, all in one place.
patchbreech isn't there yet. This section shows what works today and what is
still to come.

### Working today

- **Tested on**: we installed real updates there with patchbreech.
- **Should also work on**: these use the same package manager, but we haven't
  tested them.
- **Agent, or over SSH**: a device can be updated over SSH, without an agent on it.
  Snap, flatpak and containers do need the agent.

Snap, Docker Swarm, Podman, Kubernetes (k3s), programs installed with pipx, npm, gem,
uv, cargo, go, rustup and pip, AppImage programs, VSCodium's extensions, Nix and Guix profiles,
the lockfiles of projects, and ClamAV's, Suricata's and Pi-hole's data were tested on
Ubuntu 24.04. In Kubernetes, patchbreech updates only the
workloads you mark. Flatpak and containers were tested on Ubuntu,
Debian, Fedora, AlmaLinux, Rocky Linux, openSUSE, Arch Linux and Alpine.

| Tested on | Should also work on | Kinds of update | How |
|---|---|---|---|
| Ubuntu 20.04, 22.04 and 24.04, Debian 11, 12 and 13, Proxmox VE 9 | other releases and relatives of each | apt, snap, flatpak, containers | agent, or over SSH |
| Red Hat Enterprise Linux 8 and 9, CentOS Stream 9, Rocky Linux 8 and 9, AlmaLinux 8 and 9, Oracle Linux 8 and 9, Amazon Linux 2023, Fedora 40 and 42, Mageia 9 | other releases of each | dnf (versions 4 and 5), flatpak, containers | agent, or over SSH |
| SUSE Linux Enterprise 15 SP5, openSUSE Leap 15.5 and 15.6, openSUSE Tumbleweed | other releases of each | zypper, containers | agent, or over SSH |
| Amazon Linux 2 | Red Hat Enterprise Linux 7, CentOS 7 and what else was built before dnf | yum | agent, or over SSH |
| Arch Linux, Manjaro | EndeavourOS and other relatives | pacman, containers | agent, or over SSH |
| Alpine 3.18, 3.19, 3.20 and 3.21 | other Alpine releases | apk, containers | agent, or over SSH |
| Windows 11, Windows Server 2025 | Windows 10, Windows Server 2016 to 2022 | Windows Update, Chocolatey, Scoop, and winget (on Windows Server through Microsoft's PowerShell module, where winget itself cannot start from the system account) | agent |
| FreeBSD 14.4 | earlier FreeBSD releases | freebsd-update for the base system, pkg for applications | agent, or over SSH |
| FreeBSD 15.0 | | pkg, for the base system and applications alike | agent, or over SSH |
| OpenBSD 8.0 | other releases that OpenBSD still supports | syspatch for the base system, pkg_add for packages | agent, or over SSH |
| NetBSD 11.0 | earlier NetBSD releases | pkgin, for packages | agent, or over SSH |
| DragonFly BSD 6.4 | | pkg, for packages | agent, or over SSH |
| Gentoo | | portage | agent, or over SSH |
| Void Linux | | xbps | agent, or over SSH |
| Slackware 15.0 | | slackpkg | agent, or over SSH |
| XCP-ng 8.3 | | yum | agent, or over SSH |
| NixOS 26.11 | other NixOS releases | nixos-rebuild, for the whole system | agent |
| Guix System 1.5.0 | | guix pull and guix system reconfigure, for the whole system | agent |
| OmniOS r151060, OpenIndiana Hipster 2026.10 | Solaris 11 | pkg, for the whole system | agent, or over SSH |
| OPNsense 26.7 | other supported releases | OPNsense's own update, for the whole firewall | over SSH from an agent elsewhere |
| TrueNAS Community Edition 25.10 | other supported releases | TrueNAS's own update, for the whole system | over SSH from an agent elsewhere |
| OpenWrt 22.03, 23.05 and 24.10 | other releases that use opkg | opkg | over SSH from an agent elsewhere, or on the device |
| OpenWrt 25.12 | later releases, which use apk | apk | over SSH from an agent elsewhere, or on the device |
| macOS 15 on an Intel Mac, macOS 26 on a Mac with an Apple chip | other releases of macOS | Homebrew | patchbreech Personal |

### Built, but not tested on a real machine yet

We wrote these from the makers' documentation and had nothing to try them on so far.
If you try one, [tell us how it went](https://github.com/SkYn3t-Lab/patchbreech/issues).

| What | What patchbreech does |
|---|---|
| More on a Mac | Installs macOS's own updates, and looks after a Mac from the portal. |
| HP and Lenovo computers | Installs their firmware and driver updates on Windows. The same already works on Dell computers. |
| Microsoft Office | Updates Office where Windows Update doesn't bring its updates. |
| Developer tools | Lists the extensions of Visual Studio Code. |
| More Linux systems | Finds and installs updates on OpenMandriva. |
| Firewalls | Updates pfSense with its maker's own tool. The same already works on OPNsense and TrueNAS. |
| Virtualization hosts | Updates Hyper-V Server. Proxmox VE and XCP-ng are tested and work. |
| containerd without Kubernetes | Tells you which containers are outdated. |
| Older Windows versions | Tells you which updates Windows 7, Windows 8.1 and Windows Server before 2016 are missing. It installs nothing on them. |
| Network equipment | Tells you which version Cisco, Juniper, MikroTik and Fortinet devices run. It installs nothing on them. |
| Storage servers and VMware ESXi | Tells you which version Synology, QNAP, Unraid and ESXi machines run. It installs nothing on them. |
| AIX and HP-UX | Tells you what is installed. It installs nothing on them. |
| Phones, tablets and Chromebooks | Tells you which version each one runs, if you manage them with Microsoft Intune or Google Workspace. These devices don't let another program install updates. |

### Planned

These don't work yet.

| What | What it will do |
|---|---|
| Drivers and firmware from other makers | Install them the way it works on Dell computers today. |

[The feature list](docs/FEATURES.md) has every item, finished and planned, and how
each one was tested.

## How it fits together

| Part | Command | What it does |
|---|---|---|
| Portal | `patchbreech portal` | The website and the API. It knows your devices and their waiting updates, and plans the work. |
| Agent | `patchbreech agent` | Runs on each machine. It looks for updates, reports them to the portal and installs what the portal asks for. It only connects out, so no port has to be opened. |
| Gateway | `patchbreech gateway` | Connects machines without internet access to the portal and to their updates. |
| Personal | `patchbreech home` | Everything one home computer needs, without a portal. |
| Container updater | `patchbreech run` | Updates the containers of one machine on a schedule, without a portal. |

## Where things are

| Path | What it holds |
|---|---|
| `cmd/patchbreech/` | The entry point: the subcommands, and the standalone updater's schedule. |
| `internal/agent/` | The agent: scanning, talking to the portal, and looking after devices that cannot run one. |
| `internal/updates/` | Finding and applying updates, one file for each kind (`apt.go`, `dnf.go`, and so on), with the containers, what an update fixes, and carrying out the steps of a job. |
| `internal/portal/` | The portal: its state and API, jobs and tags, its pages (`web/`) and the steps of its database (`migrations/`). |
| `internal/gateway/` | The gateway, and its mirror for container registries. |
| `internal/mcp/` | The server of the Model Context Protocol, a client of the portal's API. |
| `internal/complete/` | What the Tab key offers in a shell. |
| `internal/support/` | End-of-support dates for systems, and rules about software. |
| `internal/guests/` | Virtual machines, shut down before their machine restarts and started after it. |
| `internal/services/` | Installing any part as a service of the machine. |
| `internal/model/` | What travels between an agent and a portal. |
| `internal/postgres/` | A PostgreSQL client on the standard library. |
| `internal/hostos/`, `logs/`, `cron/`, `environ/`, `text/`, `version/` | Running commands, the log, schedules, settings, words, and the version. |
| `docs/` | The manual: see [Documentation](#documentation). `openapi.json` there is part of the program (`embed.go`). |
| `tests/` | End-to-end tests, most of them a shell script that takes the built binary, with what they share beside them; `tests/browser/` drives a real browser. |
| `tools/` | The scripts that build the Windows installer and the Linux packages, and the scripts that make the images in `assets/`: the banner and icon, the tour (`demo.sh`, then `readme-shots.py`, then `make-tour.py`), and the pictures of patchbreech for one computer (`home-shots.py`). `ansible/` and `terraform/` apply a portal's setup from a file ([API.md](docs/API.md#the-setup-as-a-file)). |
| `assets/` | The banner, the icon and the pictures of the portal. |

## License

patchbreech has [a license of its own](LICENSE), about two pages long. In short:

- **At home it is free**, on as many of your own computers as you like.
- **Companies and other organizations can use it for free on up to 25 machines.**
  Test machines count too. For more, you need a license from us. Write to
  [patchbreech@skyn3tlab.com](mailto:patchbreech@skyn3tlab.com).
- **You can read the code, change it and pass it on** under the same license. You
  can't sell it or offer it to others as a service without an agreement with us.
- **Each version becomes MIT-licensed four years after it came out.** From then on
  anyone may use it for anything.

Containers don't count as machines. This is a summary; the [LICENSE](LICENSE) file is
what counts.

The window of patchbreech Personal uses two typefaces, Rokkitt and Hanken Grotesk.
They are under the SIL Open Font License, which is next to them in
`internal/home/web`.
