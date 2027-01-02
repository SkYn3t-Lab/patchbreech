# Changelog

What each version of patchbreech added, changed or mended, newest first.
The version at the top is the one the program in this tree says it is; a
test fails when the two disagree. A version's entry is also the text of
its release on GitHub.

## 27.1.0 - 2027-01-01

**A new release on an OpenWrt router, the way OpenWrt documents it**

- patchbreech now downloads OpenWrt's official image for the router, compares it with the
  checksum OpenWrt publishes, writes it with the router's own `sysupgrade`, and then
  installs the packages you had added again. Before, it put a tool on the router and had
  OpenWrt's server build an image for it, which could mean hours in a queue.
- From 24.10 it goes to the stable release, 25.12, in one step instead of two. From an
  older release it goes one series at a time, as OpenWrt supports it. Releases before 24.10
  can now be upgraded too.
- A package the new release does not have is named in the job.
- A router that would not be back on the internet without an added package, such as the
  driver of a USB modem or a program for encrypted names, is left alone, and the job says
  which package it is.

**Mended**

- On a device's page, its own log no longer touches the boxes above it.

**Gone**

- The kind `container-packages`, which updated the packages inside a running container.
  What it changed was lost when the container was made again. patchbreech still shows what
  is out of date inside containers, and still replaces a container when there is a newer
  image for it. A job or a policy that names only this kind installs nothing.

## 26.12.39 - 2026-12-31

Everything here was tried on the real thing for the first time, and what went wrong
there is mended.

**Now tested on real systems**

- **OpenBSD 8.0, NetBSD 11.0, DragonFly BSD 6.4, Gentoo, Void Linux, Slackware 15.0,
  NixOS 26.11, Guix System, OmniOS r151060, OpenIndiana 2026.10, OPNsense 26.7,
  TrueNAS 25.10 and XCP-ng 8.3**, each with real updates installed by patchbreech.
- **Podman, Kubernetes, Chocolatey and Scoop.**
- **Programs installed with uv, cargo, go, rustup and pip**, AppImage programs, VSCodium's
  extensions, Nix and Guix profiles and the lockfiles of projects.
- **ClamAV's virus definitions, Suricata's rules and Pi-hole's blocklists.**
- **patchbreech Personal's own window on FreeBSD 15.1.**

**Mended**

- **Devices looked after over SSH are recognized whatever shell their account has.**
  An OPNsense firewall, whose root account uses csh, was taken for plain FreeBSD, and
  none of its updates were found.
- **OPNsense and pfSense** restart themselves at the end of their update. patchbreech
  waits until the firewall is back and then says how it went, instead of calling the
  update unconfirmed.
- **An agent that looks after many devices is much quicker.** After a job it scanned its
  own machine and all of its devices again; now it scans only the device the job was on.
  A device that disappears during a job no longer holds the agent up for good.
- **NixOS** updates are installed by an agent that runs as a service; it could find them
  and not install them. If your agent runs on NixOS, add the line
  `restartIfChanged = false;` to its service, as [UPDATES.md](docs/UPDATES.md) shows.
  patchbreech Personal can now run there too (`patchbreech home --user NAME`).
- **NetBSD**: the updates of its packages are found when patchbreech runs as a service,
  and over SSH.
- **DragonFly BSD**: the updates of its packages are found when patchbreech runs as a
  service.
- **FreeBSD and DragonFly BSD**: `pkg` updates itself before anything else, and the new
  `pkg` sometimes cannot read the package lists the old one left. It then calls
  everything up to date, and patchbreech believed it: it said an update was installed
  that was not. Now the lists are fetched again and the update is installed.
- **FreeBSD 15.0**: its package repository is now built for 15.1, and `pkg` refuses the
  lists of a newer release. patchbreech says that, and that FreeBSD has to be upgraded
  first, instead of finding nothing.
- **Void Linux**: while `xbps` itself has a newer version, all the other updates are
  listed too; before, only `xbps` was. A new service is no longer restarted the moment
  it has started, which cut off its first refresh of the package lists.
- **uv**: a tool installed with a version constraint, such as `pycowsay==0.0.0.1`, is
  shown as held, with the command that moves it. uv keeps to that constraint, so the
  update was offered and then stayed pending after its installation.
- **yum** is asked first what installing an update would bring with it, as dnf, apt and
  zypper are. On XCP-ng one update of wget brought 65 more as dependencies; a job that
  leaves some updates out now keeps those from arriving that way.
- **AppImage programs from GitHub releases** are updated; their new file was looked for in
  the wrong place, and the update failed.
- **A computer on which patchbreech finds nothing it can check says so.** It used to look
  up to date.
- **OmniOS**: an update that waits for its restart counts as installed, and is not
  offered a second time.
- **Podman**: when several containers use one image, all of them are updated. A
  container without a health check no longer makes the update wait.
- **Kubernetes**: a new version has to stay up for a while before it counts as working.
  One that stopped right after its start is now set back.
- **Chocolatey and Scoop**: the programs they installed stand on patchbreech Personal's
  list by themselves and can be uninstalled there. When Scoop fails, you see what it said.
- **FreeBSD**: packages of the base system and drivers of the display are no longer
  listed as programs to uninstall, and Python modules that came with FreeBSD's packages
  are no longer offered an update by pip.

## 26.12.38 - 2026-12-28

Version 26.12.37 had no downloads, so everything listed under it below comes with
this one.

- **On a Mac, programs you installed for yourself with rustup, npm, pipx and the
  like are found whatever groups your account is in.** 26.12.37 left them out, with
  the words "invalid argument", for an account in more than 16 groups, which is
  common on a Mac.

## 26.12.37 - 2026-12-28

**macOS**

- **patchbreech Personal has its own window on a Mac**, the fox in the menu bar, an
  application in the Applications folder, and an installer you double-click.
- **A Mac shows what it is and what is installed on it**, programs from Homebrew
  included.

**More programs are kept up to date**

- **Programs from language tools**, such as pipx, npm, cargo, go, gem and rustup,
  for each person who has some.
- **AppImage programs, Nix and Guix profiles, and extensions of code editors.**
- **Microsoft Office** on Windows.
- **Virus definitions of ClamAV and the rules of Suricata.**
- **The libraries a project uses**: patchbreech reads the project's lockfile and
  tells you which ones have known vulnerabilities. It changes nothing there.
- **On Arch Linux and Alpine, security updates are now marked as such.**
- **On FreeBSD you see which security problems an update of the base system
  fixes**, and for a container how many of its known problems a newer image fixes.
- **Pi-hole's blocklists** can be refreshed like any other update.
- **Known vulnerabilities that nobody has fixed yet** are listed for Debian and
  Ubuntu, apart from those an update fixes. The portal fetches the lists from Debian
  and Ubuntu once a day (`--debian-security-data` and `--ubuntu-security-data`;
  `none` turns one off). Ubuntu's list leaves out its kernels, and the page says so.

**More systems**

- **OpenBSD, NetBSD, DragonFly BSD, Void Linux, Gentoo and Slackware**: their
  updates are found and installed.
- **OPNsense, pfSense and TrueNAS** are updated with their maker's own tool. The
  package updates that their makers don't support are no longer offered there.
- **NixOS and Guix System** are updated as a whole. If you keep your NixOS in a
  flake, patchbreech tells you what is newer and leaves your files alone.
- **illumos and Solaris 11** are updated as a whole, and OpenMandriva and XCP-ng
  through dnf and yum. An XCP-ng host's virtual machines are shut down before it
  restarts and started again afterward.
- **The portal hands out the program** for the BSDs, illumos and Solaris too, so the
  one-line installation works there.

**More container systems**

- **Podman and Docker Swarm**: containers and services are updated.
- **Kubernetes**: patchbreech tells you which workloads have a newer image. It
  updates only the ones you mark, and sets one back when the new version does not
  start.
- **containerd**: patchbreech tells you which containers have a newer image.
- **A machine's container engines can fetch images through the gateway**, the
  part of patchbreech that machines without internet access use. The agent sets
  the engine up for you when you ask it to (`--engine-gateway`), and puts the
  settings back when you remove it.

**The portal**

- **Say who hears about a job** when it starts and when it ends, by mail or through
  a webhook.
- **Set a goal with a date**, such as "every critical update installed by June 1",
  and follow how far you are.
- **Bring in a list of devices from a file.** The portal shows what would change
  before you agree.
- **Give a job more than one owner.**
- **A person's account can be made at their first sign-in** through your identity
  provider, with the role their groups give them.
- **A mailed report can carry its spreadsheet.**
- **You can turn passwords off**, so that everybody signs in through your identity
  provider. The administrator token still works if the provider is down.
- **Signing out of patchbreech can sign you out at the provider too**, when it is
  connected through OpenID Connect.
- **Your own tags come first** wherever you choose a tag, before the ones patchbreech
  makes by itself.
- **More identity providers work**: those that sign with ES256 or ES384, and those
  that encrypt what they send over SAML.

**Devices that cannot run patchbreech**

- **Network equipment** from Cisco, Juniper, MikroTik and Fortinet, **storage
  servers** from Synology and QNAP and with Unraid, **VMware ESXi, AIX and HP-UX**
  can be shown in the portal, over SSH. So can anything that answers SNMP, and
  Windows machines over WinRM, Windows 7 and 8.1 among them. patchbreech tells you
  what they run and installs nothing on them.
- **Phones, tablets and Chromebooks** that you manage with Microsoft Intune or Google
  Workspace are shown in the portal: which version each runs, whether a newer one is
  out where its maker says so, and when a Chromebook's updates end.
- **An agent that looks after more than 200 devices now reports all of them.** Until
  now the portal left the rest out without saying so.

**Mended**

- An agent warned every half hour that it could not read what some updates in a
  container fix, when they came from a repository other than Debian's or Ubuntu's.
  Nobody publishes that for them, so it no longer asks.

**The manuals**

- The manuals for the portal, containers, updates and the API are rewritten in
  plain words.

Much of this was written from the makers' documentation. The feature list says for
each part whether we have tried it on a real machine.

## 26.12.36 - 2026-12-28

**The license**

- **patchbreech has a license of its own**, the patchbreech License 1.0, in place
  of the Business Source License. It is free at home, and free for companies and
  other organizations on up to 25 machines. Test machines count too. The file
  `LICENSE` has the terms, in about two pages.

**Jobs and policies**

- **A job can install, uninstall and roll back software by its name**, on one
  device or on a thousand. Each device has to allow it (`--allow-software`), and a
  package that others need is not taken away.
- **Larger steps.** After the first devices, a job can go on with 10 percent at a
  time, for example, and wait an hour between steps. It stops when a step has a
  failure.
- **One job after another**: the second starts only when enough devices succeeded
  in the first.
- **Devices that were away, or join later,** can still get a job's work until a
  date you choose.
- **Start times can be spread over the window**, and devices can download their
  updates hours ahead.
- **People are warned before a restart**, and can put it off by an hour as often
  as you allow.
- **A limit** on how many updates one run installs, security fixes first.
- **A program of your own** can run on a device before and after a job.

**Windows**

- **Chocolatey and Scoop**: their programs are found and updated. This was built
  from their documentation and has not been tried on a real computer yet.
- **Drivers and optional updates are separate from other Windows updates.** If a
  job or policy of yours names "Windows Update", it no longer installs drivers or
  optional updates. Tick those as well if you want them. A job that names no kind
  still installs all of them.

**The container updater** now does what Watchtower does. The manual has a table
with each of Watchtower's options and labels and what it is called here.

- **It tells you what it did**, by mail or in Slack, Teams, Discord, Telegram,
  Matrix, ntfy, Gotify, Pushover, Signal, MQTT, or a program of your own.
- **It answers HTTP requests**: start an update from another program, see what is
  waiting, or collect its numbers with Prometheus.
- **You can choose containers by a pattern or a label**, update them one at a time,
  and say which ones need each other.
- **Commands of yours can run around an update**, inside the container or on the
  host, and can put the update off.
- **It reaches engines over the network**, several at once, and registries through
  mirrors, sign-in helpers and your own certificates.
- **New images can wait** until they are some days old, and nothing is downloaded
  when the disk is nearly full.
- **An image can be built again from its Git repository** when the branch moves.

**macOS**

- **patchbreech Personal could not be installed on a Mac.** It was taken for a
  router. This is mended.

## 26.12.35 - 2026-12-28

- **New license.** patchbreech now uses the Business Source License 1.1. It is still
  free at home, and free for companies and other organizations on up to 25
  machines. For more than 25, an organization needs a license: write to
  patchbreech@skyn3tlab.com. Each version becomes MIT-licensed four years after it
  came out. The exact terms are in the file `LICENSE`.
- **The README and the start of every manual are easier to read.** They say in
  ordinary words what patchbreech does, which of the two editions is for you, what it
  costs and how to install it.

The program itself works exactly like 26.12.34.

## 26.12.34 - 2026-12-28

- **patchbreech Personal no longer says "Up to date" of a computer it has not
  checked yet.** For the moment after a start, before the check for updates is
  done for the first time, the window says "Not checked yet", and so does the
  icon beside the clock.
- **patchbreech Personal is for all of your home computers.** The README and the
  manual said "one computer of your own". It goes on as many as you like, each
  looks after itself, and none needs a server. The manual shows how to give one
  computer the schedule of another.
- **A file written by Windows PowerShell's `>` is read.** It writes UTF-16, and a
  schedule, a portal's setup, a password or an enrollment token in such a file
  was refused or taken for a wrong one.

## 26.12.33 - 2026-12-28

Two editions: **patchbreech Personal** for one computer of your own, and
**patchbreech Managed** for machines that a portal looks after. It is one program,
free in both, and the README and the manuals say which is which.

- **Personal has installers of its own.** On Windows, double-click
  `patchbreech-personal-<version>.msi`; on Debian, Ubuntu, Fedora, Red Hat,
  openSUSE and their relatives, install the `patchbreech-personal` .deb or .rpm.
  It starts at once, for the person who installed it, and its window asks how
  updates are to be installed before anything is. A newer installer goes over the
  older one, and what you chose stays. `patchbreech install home` goes on working,
  and is the way everywhere else.
- **Removing Personal** takes the program and its open windows along. What you
  chose and the history are kept for the day it is installed again; `apt purge`
  removes them too.
- **A computer has one edition, never both**: each would install the same updates
  by a schedule the other knows nothing of. `patchbreech install home` refuses a
  computer that has an agent, `patchbreech install agent` one that has Personal,
  and so do the installers and packages. A computer that has both already keeps
  them, and each can be brought up to date.
- The agent's installer and packages are called what they were:
  `patchbreech-agent-<version>.msi` and the `patchbreech` .deb and .rpm.
- Tried on Windows Server 2025 with Microsoft Defender on, Ubuntu 24.04, Rocky
  Linux 9 and openSUSE Leap 15.6: installed, refused beside the other edition,
  replaced by a newer one, removed, and installed again.

## 26.12.32 - 2026-12-27

For companies: accounts kept by your identity provider, a second person's
approval, a second factor for everybody, deadlines for security fixes, webhooks
and the setup as a file. And the Tab key.

**Make a backup first** (`docs/BACKUP.md`). The database takes five steps (22 to
26) when this version first starts, which is one way: an earlier version cannot
read it afterward.

**Agents that the Windows installer put there** may need one step first: the
installers of 26.12.9 to 26.12.13, 26.12.15, 26.12.17, 26.12.18, 26.12.20 to
26.12.23, 26.12.28, 26.12.29 and 26.12.31 were built with one of their steps in
the wrong place, and Windows can neither remove them nor put a newer one over
them (error 2731). `tools/windows/repair-installed.ps1`, run once as an
administrator, mends that. Agents that update themselves go on doing so, and one that
the portal's own line installed is not concerned. The installer is built in the
right order now, and the build refuses any other.

### Accounts kept by your identity provider

- **Admin, Sign-in providers, Accounts it makes** lets a provider make, turn off
  and remove the accounts of the people it gives the portal to, by SCIM 2.0. It
  shows the address and the token the provider needs, and you choose the role a
  new account gets. The token is shown once and kept as a hash. The provider may
  say the role itself when you allow it, and never one that holds more than your
  own.
- An account the provider made has no password: its person signs in through the
  provider, and is known at the first sign-in by the identifier the provider
  gave, never by a name or an address.
- The provider sees the accounts it made and those a person connected to it, and
  no other. An account of the portal's own is not shown to it, not changed and
  not taken over.
- Turning somebody off at the provider signs them out here everywhere. The
  Accounts page says which accounts a provider keeps, and everything it does is
  in the activity record.
- For an OpenID Connect provider that makes accounts, the portal asks for the
  scope `profile` as well, because Microsoft Entra names a person as its
  provisioning knows them only then.
- Tested with the requests that Microsoft's and Okta's own pages print, and not
  yet against either service.

### A second person's approval

- **Settings**, under Jobs, names on how many devices a job needs one. It is off
  until you set it. Such a job waits until somebody approves it who neither made
  it nor asked for the run nor changed a script it uses. One person making a job
  and another starting it counts as two.
- For a job or a policy on a schedule one approval stands until the job, or a
  script it runs, is changed.
- The Jobs page marks a job that waits, its own page says for whom, and the API
  says who made and who approved each job. An API key counts as the account it
  belongs to.

### Signing in

- A setting under **Signing in** requires a second factor of every account. It is
  off until you turn it on. An account without one that signs in with its
  password sets one up before it can open any other page. Sign-ins through a
  provider, where the provider asks for its own factors, the administrator token
  and API keys go on as before.
- The account page lists every browser you are signed in on: which browser on
  which system, since when, from which address, through which sign-in provider,
  when it was last used and when it ends. Tick the ones to sign out, or sign out
  all but the one you are at, after your password. Browsers that were signed in
  before this version stay signed in, and their rows say "not recorded".
- Words that are easy to guess count for nothing in a new password: it needs 12
  characters beside the account's own name and address, the name patchbreech, and
  the words you list under **Settings**, Signing in: the names of your
  organization, its products and its towns. A long password may hold them.
  Passwords that are in use go on working.
- The manual says how long each secret lives and how it is replaced
  (`docs/PORTAL.md`, "Secrets").

### Deadlines for security fixes, and how long patching takes

- **Settings** has a deadline in days for a vulnerability that attackers are
  known to use and one for each severity. They are off until you set them, and
  they install nothing: they say whether your policies are quick enough. A tag
  can say how important its devices are (low, moderate, high) and give their
  fixes deadlines of their own.
- The **Patching times** page, under Patches: for each urgency and importance,
  the share installed by its deadline, the mean and median time, and what waits
  and is late. It is the table NIST's guide to patch management (SP 800-40r4)
  gives in section 3.6. Also as a spreadsheet and as a number for monitoring. The
  counting begins with this version.
- A held name can have a day to look at it again. From that day on the Dashboard
  asks for it; nothing is let go by itself. The reason and the day of a hold can
  be changed.

### Webhooks

- **Admin, Webhooks**: the portal calls an address when something happens, a
  channel in Slack, Mattermost or Microsoft Teams, or a program of yours. It can
  be told that a job or a policy has finished or waits for approval, that a
  critical security update is newly pending or attackers begin to use what a
  pending one fixes, that more fixes are past their deadline, that updating
  stopped somewhere, that a device was added, and that sign-ins were paused.
- A webhook's address lets whoever has it post there, so it is given in a file,
  in the folder named with `--webhook-secrets`; the page and the database hold
  the file's name. A second line in the file is a secret that calls to a program
  are signed with, after the Standard Webhooks specification.
- A call that is not taken waits, over a restart too, and is tried again for a
  day, later each time.

### The setup as a file

- `patchbreech api export-setup` writes the portal's settings, roles, tags with
  their rules, scripts, held names, software rules, package checks, programs from
  a publisher's releases, webhooks, and the jobs and policies on a schedule as
  one JSON document. Everything in it goes by its name, so it fits another
  portal, and no secret is in it.
- `patchbreech api apply-setup --setup fleet.json` makes a portal hold what the
  document says. `--dry-run` names every change and makes none. A section that is
  not in the document is left alone, and what a section does not name stays
  unless `--prune` is given. All of it is looked over before anything is changed,
  and applying it again changes nothing.
- A job, a tag's rule, a hold's reason and a software rule's name can be changed
  in place this way; a job keeps what it has run. A key needs what each section's
  page needs, and a job what the job does to its devices.
- A module for Ansible, with its check mode and its diff, and one for Terraform
  and OpenTofu are in `tools/` (`docs/API.md`, "The setup as a file").

### Commands, the API and an AI assistant

- `patchbreech completion bash`, `zsh`, `fish` or `powershell` prints a few lines
  for the shell's own startup file. After that the Tab key offers every command
  of `patchbreech home` and `patchbreech api`, each command's options, and the
  values of an option that has a fixed list of them.
- Provisioning, patching times, a tag's plan, a hold's change, webhooks and the
  setup have their requests in the API, their commands under `patchbreech api`
  and their tools for an AI assistant.

## 26.12.31 - 2026-12-27

An AI assistant on another machine can use the portal at its own address.

- `POST /mcp` at the portal's address speaks the Model Context Protocol over
  HTTP, in both of its present revisions, with the tools that
  `patchbreech mcp` has. Until now the tools had to run on the assistant's own
  machine.
- It takes an API key as its bearer token and does exactly what that key may
  do, asked, counted and recorded like any other request of the API. It keeps
  no session.
- Tools that use a file of the machine they run on (a new enrollment token, an
  account's password) are not offered there: that machine would be the
  portal's.
- A request from a web page of another site is refused
  (`docs/MCP.md`, "At the portal's own address").

## 26.12.30 - 2026-12-26

The log can be sent on to a log server or a SIEM as it is made.

- `--log-server tls://logs.example:6514` has the portal send every line of its
  log on: every sign-in and every refused one, everything a person or a program
  changed, every job and how it ended. The gateway takes the option too.
- A line is a syslog message (RFC 5424) over TLS, or over TCP or UDP for a
  server on the same machine, with what somebody did marked as an audit.
  `--log-server-ca` names a certificate authority of your own.
- It is set where the program is started and not on a page, so nobody whose
  doings are recorded can switch it off in the portal.
- The portal never waits for the server: lines wait in memory while it is away
  and are sent when it is back (`docs/PORTAL.md`, "The log on another system").

## 26.12.29 - 2026-12-26

The portal can be watched by the monitoring system you have.

- `GET /health` says whether the portal is well: `200` while it can save what
  it is told, `503` with the reason while its database does not answer. It
  needs no key and says nothing else, so a load balancer or Kubernetes may ask
  it every few seconds.
- `GET /api/v2/metrics` gives the Dashboard's counts and the portal's own in the
  text format of Prometheus, for an API key with **Overview** at read: devices
  by whether they report, updates pending by kind, security fixes waiting,
  vulnerabilities by rating and those attackers are known to use, policies that
  need attention, runs, refused sign-ins and memory. A key for some devices
  reads the numbers of those devices alone.
- `patchbreech api metrics` prints the same. The manual has the lines for
  Prometheus and names the numbers worth an alert
  (`docs/PORTAL.md`, "Watching the portal").

## 26.12.28 - 2026-12-26

How likely a vulnerability is to be attacked, beside how much harm it can do.

- The portal reads the day's scores of the Exploit Prediction Scoring System
  (EPSS), which FIRST.org publishes: for each published vulnerability, how
  likely it is to be attacked somewhere in the next 30 days.
- The score is a column on the Vulnerabilities page and in its spreadsheet, it
  is on each update of the Patches page and of a device, and the API has it as
  `epss` and `epss_percentile`. Of vulnerabilities rated alike the likeliest
  come first; **Likelihood** puts the likeliest of all first. Those attackers
  are known to use stay ahead of every score.
- The home version shows it on an opened update and installs the likelier of
  two equally serious updates first.
- The whole day's file, about 3 MB, is fetched at most once a day, only when a
  pending update names a vulnerability, and compared here: nothing about your
  devices is sent. `--epss-scores` names a copy of your own, or `none`.

## 26.12.27 - 2026-12-26

What decides who is signed in, and for how long, from chapter 7 of OWASP's
Application Security Verification Standard (`docs/STANDARDS.md`).

- A setting signs out a browser nobody has used for a time you choose, from 5
  minutes up. It comes as "never", as before. A job's page that renews itself
  does not count as use.
- An administrator signs one person out of every browser, or everybody: two
  buttons on the Accounts page, `sign-out` for an account and
  `POST /api/v2/accounts/sign-out` for all in the API, and
  `patchbreech api sign-out-everybody`. An account whose role holds more than
  that of who asks is left alone, and API keys go on working.
- The current password is asked for before one's email address is changed,
  before a second factor is set up, before an account is connected to a
  sign-in provider and before one's other browsers are signed out. Until now
  only a change of password and turning a second factor off asked for it.
- A wrong password given on one's account page counts as a failed sign-in, so
  a browser left open is no place to guess at it.
- A browser that signs in again ends the session it had.
- The link that adds a second factor to an authenticator on the phone itself
  works. It led nowhere until now, and the key had to be typed.
- The home version's tools for an AI assistant describe themselves in plain
  words again: a name out of the program's code had got into four of them.

## 26.12.26 - 2026-12-26

The API does what the Accounts, Roles and Sign-in providers pages do, which
completes it: every form of the pages now has its request, its tool for an AI
assistant and its command (`patchbreech api help` lists 73), or a stated
reason why it stays with a person in a browser. A test holds the pages to
that from here on.

- Accounts: `GET` and `POST /api/v2/accounts`,
  `POST /api/v2/accounts/{name}/{change}` (the role, the address, off and on,
  the second factor or the sign-in connections taken away),
  `PUT /api/v2/accounts/{name}/password` and `DELETE /api/v2/accounts/{name}`.
  No answer holds a password or anything made of one.
- Roles: `GET` and `POST /api/v2/roles`, `PUT` and
  `DELETE /api/v2/roles/{name}`, the last with `?move_to=` for the accounts
  that have it.
- Sign-in providers: `GET` and `POST /api/v2/sign-in-providers`, `PUT` and
  `DELETE /api/v2/sign-in-providers/{id}`. A provider's secret is the name of
  a file in the portal's folder of secrets, as on the page; the secret itself
  is in no request and no answer.
- `accounts` is a permission a key can hold, and only a key of an account
  whose role has it. **A key with `accounts` at `write` can make an account
  with any role its own account could give**, so it is worth as much as that
  account; every such tool is marked as destructive for an assistant. A key
  never changes its own account's rights, gives no role that holds more than
  its account's, and never leaves the portal without an administrator. No
  key made before this version holds `accounts`.
- A password reaches the portal from a file: `--password-file` of the
  commands and `password_file` of the tools name a file on the machine they
  run on, whose first line is sent. Neither takes a password typed or said.
- What stays with a person in a browser, each with its reason in the test:
  one's own password, profile, picture, theme, notices, saved views,
  sessions and second factor, connecting one's account to a sign-in
  provider, and making or ending an API key.
- One's own password and address can no longer be set on the Accounts page,
  which did not ask for the current password, nor through the API: they are
  changed on one's own account page.
- Mended: the help of the setting that pauses sign-ins said that failures
  from anywhere refuse every sign-in, which 26.12.24 had changed to the
  address and the account they came for.

## 26.12.25 - 2026-12-26

The API reaches the portal itself: its settings, its logs and the reports it
makes on a schedule. Nine requests, each with its tool for an AI assistant
and its command (`patchbreech api help` lists 60).

- `GET /api/v2/settings` gives every setting with its value, its default and
  what it can be; `PUT /api/v2/settings/{key}` sets one, checked as the page
  checks it; `POST /api/v2/settings/reset` puts all of them back; and
  `POST /api/v2/settings/mail-test` sends a test message to the address of
  the key's account.
- `GET /api/v2/logs` gives a day of the portal's own log or of one device's,
  or what the portal holds in memory, from a level up and at most 2000 lines.
- `GET /api/v2/reports` lists the reports made on a schedule with what each
  made; `POST /api/v2/reports` sets one up for the key's account, of a page
  the key may read; `POST /api/v2/reports/{id}/now`, `/off` and `/on` make it
  at once or turn it off and on; `DELETE /api/v2/reports/{id}` removes it.
- A key can hold three more permissions: `settings` at `read`, `logs` and
  `reports`. `settings` and `logs` are an administrator's, so only a key of
  such an account can have them. **No key made before this version holds
  any of the three.** A key for some devices only is refused all nine
  requests.
- The manual no longer says that settings, scripts and deleting are not in
  the API; what is left for a page alone is accounts, roles, sign-in
  providers and the API keys themselves.

## 26.12.24 - 2026-12-26

A portal that is reached over TLS holds the browser to it. **Everybody
signs in once more after this update**, where the portal runs with
`--tls-cert` or `--behind-proxy`: its cookies have new names.

- Over TLS every answer says `Strict-Transport-Security` for a year, for the
  portal's name and the names below it, so a browser that has been there
  once never asks for it without TLS again.
- Over TLS the portal's cookies are named with the `__Host-` prefix. A
  browser takes such a cookie only from the portal's own name, over TLS, and
  the portal reads the session under that name and no other, so a cookie
  planted from a neighboring name or from a page without TLS signs nobody
  in. A portal reached without TLS, as on one's own machine, keeps the plain
  names, which is all a browser accepts there.
- The content policy says `object-src 'none'` in so many words.
- Failed sign-ins, keys and enrollments are counted by the address they
  come from and by the account they name. Ten in a minute from one address
  pause that address, ten against one account pause that account, and a
  hundred from everywhere together pause all. Before, ten from anybody
  paused sign-in for everybody, so whoever could reach the sign-in page
  could keep everyone out. Behind a proxy the portal has to be started with
  `--behind-proxy`, or everybody has the proxy's address.
- [STANDARDS.md](docs/STANDARDS.md) has chapter 3 of OWASP's ASVS 5.0 (web
  frontend security), row by row; the first three changes above are what
  its reading found, and the fourth is what chapter 6 was owed.

## 26.12.23 - 2026-12-26

An AI assistant can make a token for adding devices, and never sees it.

- `create_enrollment_token` is a tool of `patchbreech mcp`. It has to be told
  a file on the machine the tools run on; the token is written there for its
  owner alone, and the answer holds everything but the token. A file that is
  there already is not written over, and then nothing is asked of the portal.
  It is marked destructive, which is what tells a client to ask its person.
- `patchbreech api create-enrollment-token --file FILE` does the same from a
  terminal. Without `--file` the token is printed once, as before.
- With this every request of the API that changes something is a tool as well
  as a command.
- [STANDARDS.md](docs/STANDARDS.md) has chapters 1, 5, 6, 7 and 10 of OWASP's
  ASVS 5.0 (encoding and sanitization, file handling, authentication,
  sessions, OAuth and OpenID Connect), row by row, and NIST's Secure Software
  Development Framework (SP 800-218), practice by practice. The two chapters
  on signing in say
  plainly what is owed: a check of new passwords against the common ones, a
  rule that makes every account have a second factor, failed sign-ins
  counted per address and per account, sign-out after a time without use,
  an administrator's sign-out of one person or of all, and the password
  asked again before one's email address or sessions are changed.
- GitHub runs the project's checks once a day as well as at every push, so
  that a hole published in Go is seen without a change to the code.
- Two unit tests hold what the page already said: a one-time code signs in
  once, and an account that is turned off, deleted or given a new password
  by an administrator is signed out everywhere at once.

## 26.12.22 - 2026-12-26

The API reaches what an administrator arranges: saved scripts, the names
that nothing installs, the rules about software, the checks tied to a package
and where a program comes from. Nineteen requests, each also a command of
`patchbreech api` and a tool for an AI assistant. Nothing in the database of
a portal changes.

- **Scripts**: `GET /api/v2/scripts` lists them without their text and `GET
  /api/v2/scripts/{id}` answers one with it; `POST`, `PUT` and `DELETE` save,
  change and delete one, and need the permission `script-editing`, which a
  key can now be given. A script that a check runs is not deleted (409).
- **The held list**: `GET`, `POST` and `DELETE` on `/api/v2/held`, limits by
  another device's version among them.
- **Rules about software**: `GET`, `POST` and `DELETE` on
  `/api/v2/software-rules`.
- **Checks tied to a package**: `GET`, `POST` and `DELETE` on
  `/api/v2/package-checks`, and `POST /api/v2/package-checks/{id}/run` sends
  one to its devices again.
- **Where a program comes from**: `GET`, `POST`, `PUT` and `DELETE` on
  `/api/v2/vendor-releases`.
- A key can be given `scripts` at `read`, and `script-editing` and `settings`
  at `write`; an account can give a key only what its own role has. No key
  that exists holds `script-editing` or `settings`.
- **A key that already holds `scripts` at `write` can do more from this
  version on**: besides running saved scripts it sees them, and it makes,
  runs and deletes checks tied to a package and says where programs come
  from, as its account can on the pages. Revoke such a key and make one
  without `scripts` if that is more than its program should do.
- Each request is refused for the reason its page's form would give, and a
  key that is for some devices only is refused all of them: these are kept
  for the whole fleet.
- Every answer of the portal is sent with `Cache-Control: no-store` unless
  it says otherwise itself. The spreadsheet of hardware and the log files
  were sent without it, so a browser could keep them.
- The list of vulnerabilities known to be exploited is taken from the
  address given and from nowhere that address sends on to. A redirect was
  followed; now the log says where it pointed, for whoever set the address
  to decide.
- [STANDARDS.md](docs/STANDARDS.md) has chapters 13, 14 and 15 of OWASP's
  ASVS 5.0 (configuration, data protection, secure coding), row by row.
- What saves a script or says where a program comes from can have code run
  on devices with the rights of the agent. For an AI assistant each such
  tool is marked destructive, and [API.md](docs/API.md) says so where the
  requests are listed.
- staticcheck reads the code as built for FreeBSD and macOS too, at every
  push and before a release. It found one comparison in the home version
  that could never be true on those two, where there is no window of the
  program's own yet; the page opened in the browser there as it should,
  and still does.

## 26.12.21 - 2026-12-26

The API changes the fleet itself: tags, tokens for adding devices, a device's
end and a run that is called off. Each is a request, a command of
`patchbreech api` and, but for one, a tool for an AI assistant. Nothing in
the database of a portal changes.

- **Tags**: `POST /api/v2/tags` makes one, by hand or by a rule; `DELETE
  /api/v2/tags/{name}` deletes it; `PUT /api/v2/devices/{id}/tags` sets what
  one device carries; `POST /api/v2/tags/{name}/devices` puts a tag on up to
  2000 devices or takes it off. A key can be given `tags` at `write`.
- **Adding and ending devices**, the new permission `enrollment`: `GET`,
  `POST` and `DELETE` on `/api/v2/enrollment-tokens` list the tokens in
  force, make one and withdraw one, and `POST /api/v2/devices/{id}/end` ends
  a device's access. Only an account whose role may add devices can have such
  a key, which of the built-in roles is the admin.
- **`POST /api/v2/runs/{id}/cancel`** calls off a run that no device has
  started.
- **A key that is for some devices only** makes no tag, moves none and makes
  or reads no token: a tag decides which policies reach a device, and a token
  lets any machine join. It may end a device of its own and cancel a run of a
  job it may see.
- **No tool for an assistant makes a token**, since a token is a secret and
  what an assistant reads stays in its conversation: `patchbreech api
  create-enrollment-token` makes one from a terminal. Deleting a tag, ending
  a device and withdrawing a token are marked destructive.
- A request that is right and cannot be done as things stand answers 409: a
  tag a job still orders by, a run that has started.
- `patchbreech api set-device-tags --tags ""` is the empty list, which takes
  every tag off; before, an option given empty counted as not given.
- No key that exists gains anything: `tags` at `write` and `enrollment` are
  given to a key when it is made.
- **A log line cannot be forged by what a request or a device sends.** A
  value with any character that is not printable is now written in quotes
  with that character escaped: before, a carriage return in a request's path
  went into the portal's log as it came and could draw over the line on a
  terminal. A line of a device's own log is made one line before it is kept.
- An account's password is stretched by Go's own `crypto/pbkdf2` in place of
  the same function written out by hand. The result is the same, so every
  password that is kept still fits.
- The portal no longer answers `/static/` with the list of its pages' own
  files (styles, scripts, typefaces); each is still answered by its name.
- [STANDARDS.md](docs/STANDARDS.md) has chapters 2, 8, 11, 12 and 16 of
  OWASP's ASVS 5.0, on validation, authorization, cryptography, secure
  communication and logging, requirement by requirement, with what is not
  done said as such.

## 26.12.20 - 2026-12-26

The portal's API from a terminal, and a limit on how often a key asks.
Nothing in the database of a portal changes.

- **`patchbreech api`** asks a portal through its API from a terminal or a
  script, with a command for each request: `patchbreech api list-devices`,
  `patchbreech api install-updates --id ... --updates security`, and so on.
  `patchbreech api help` lists them, a command with `--help` says what it
  does and takes, and `--all` fetches a whole list page after page. The
  commands are made from the table the assistant's tools are made from, and
  a test holds both to the API's description.
- **A key is answered 600 requests in a minute.** Past that the API answers
  429 with `Retry-After`, the seconds until the next minute. Before, only
  failed attempts were limited.
- Every answer of the API carries `Cache-Control: no-store`.
- **Behind a proxy, the portal's log names the address the proxy saw**: the
  last one of `X-Forwarded-For`. Before, it named the first, which a client
  can write itself, so a refused sign-in could be logged as coming from any
  address.
- **A page given as an update source on the home version is fetched from
  public addresses alone.** Before, the service would ask for a page on the
  computer itself or inside the network when given its address.
- `docs/STANDARDS.md` says what the API, the tools and the commands are held
  to (OWASP's API Security Top 10, the Model Context Protocol's security
  practices, NIST SP 800-40r4), how each point is met and what is still owed.

## 26.12.19 - 2026-12-26

The program explains itself, and the home version can be used by an AI
assistant and by another program. Nothing in the database of a portal changes.

- **`patchbreech home mcp`** gives an AI assistant every command of the home
  version as a tool, over the Model Context Protocol on standard input and
  output. A tool that installs, uninstalls, rolls back, restarts or deletes is marked
  destructive, and nothing an assistant sends is read as an option of a
  command.
- **Another program on the same computer can ask the home service over HTTP**:
  reading needs nothing, as before, and changing takes the key as a bearer
  token. `docs/HOME.md` lists every route, and a test holds that list to the
  service.
- A request that changes something has to say it is JSON
  (`Content-Type: application/json`), or it is answered with 415.

- **`patchbreech help`** lists the parts of the program. Before, the word was
  taken for the name of a container by the standalone updater.
- **`patchbreech home help`** lists every command of the home version with what
  is written after it and what it does. Before, `--help` there printed the
  options of the service, and `help` was refused.
- **A command with `--help`** says what it takes and does and lists its
  options, on standard output and with exit status 0.
- `patchbreech home updates` says when a version is skipped.

## 26.12.18 - 2026-12-26

A skipped version can be taken back. Nothing in the database of a portal
changes.

- **A version of an update that was skipped is offered again when asked**: by
  **Offer again** on the program's row under Software, and by
  `patchbreech home skip --back`. Before, a version skipped by mistake stayed
  skipped until a newer one came out.

## 26.12.17 - 2026-12-26

The commands of the home version do everything its window does, and work as
the manual writes them on Windows. Nothing in the database of a portal
changes.

- **A command for everything the page does.** New: `patchbreech home skip`
  (pass one version over), `policy` (a program updated automatically, only when
  asked, or never), `source` (look at a publisher's download page, keep it as
  a program's update source, or forget it), `leftovers` (list, delete or keep
  what an uninstalled program left behind), `restart`, `notifications` and
  `setup` (the first screen). `schedule` changes one thing by an option of its
  own, such as `--days mon,thu --from 03:00`, where it took only a whole file.
  `history` prints all of it, where it stopped at 200 lines, with a failure's
  reason, and `programs` says how each program is updated. An option may stand
  after a name as well as before it.

- **On Windows `patchbreech` is typed by its name.** `patchbreech install`
  and the Windows installer put the program's folder at the end of the
  machine's PATH, for a terminal opened from then on, and the uninstall of the
  last part takes it out again, leaving every other entry as it was. Before,
  each command needed the program's whole path.
- **A word that is no command of `patchbreech home` is refused** with the
  commands there are, and exit status 2. It used to be taken for the start of
  the service, which then failed on its port.

## 26.12.16 - 2026-12-26

The home version has a window of its own on a Linux desktop. Nothing in the
database of a portal changes.

- **On Linux the page opens in a window**, drawn by GTK 3 and WebKitGTK as the
  desktop brings them, with the same title bar, first screen and small window
  as on Windows. Where the desktop has not got them the page opens in the
  browser, as before, and `patchbreech home open` says why.
- **The fox stands beside the clock on Linux**, in every tray that takes a
  StatusNotifierItem (Ubuntu's, KDE's, XFCE's), with the same pictures, menu and
  notifications as on Windows.
- **`patchbreech install home` puts patchbreech in the applications menu** of a
  desktop on Linux and FreeBSD, and `patchbreech uninstall home` takes it out.
- The page fits its window in Safari and in every other browser built on
  WebKit: its foot was cut off there.
- **What Debian and Ubuntu updates fix is read again on a machine with a
  container that cannot fetch changelogs.** One such container made the agent
  stop asking for half an hour on the whole machine, so security updates were
  missing their CVE numbers, and some were not marked as security updates. Now
  only that container is left alone.
- **What the updates of a Debian or Ubuntu image fix is read although the image
  has no certificates**, as most have not: the agent fetches those changelogs
  for it, from the places where Debian and Ubuntu publish them and nowhere
  else.

## 26.12.15 - 2026-12-26

patchbreech for one computer of your own: no portal, no database, no account.
Nothing in the database of a portal changes.

- **`patchbreech install home`** makes it a service of the computer, with a
  page of its own that only that computer can open. On Windows the page has a
  window, a small one behind an icon beside the clock, an entry in the Start
  menu and notifications that Windows keeps. On Linux, FreeBSD and macOS it
  opens in the browser. The manual is `docs/HOME.md`.
- **Every program is a patch of a quilt**: its size is how far the program
  reaches, its color and sign how serious the update is.
- **Updates**: all, the security updates alone, or the ones you tick; now, at
  a time you choose, or on a schedule with its own days, time and latest
  start, and security updates apart from it. Skip a version, or leave a
  program out.
- **It waits for a better moment**: while a program fills the screen, during a
  call, on battery and on a metered connection. It wakes a sleeping computer
  for a run, if you let it.
- **Uninstall** a program, with or without an update, apps of the Microsoft
  Store included. The page says how far it is and for how long. An
  uninstaller that asks questions is opened on your screen, and Cancel ends
  it. What the program leaves behind is shown, folder by folder with its
  size, and deleted only when you choose it.
- **Roll back** the last update where the source still has the version
  before; History keeps it all.
- **Exploited in the wild**: an update that fixes a vulnerability on the list
  of the US agency CISA is marked and goes first. The list is fetched, and
  nothing about the computer is sent.
- **Set update source**: a Windows program that no package manager knows is
  followed by its publisher's download page or its project on GitHub, and a
  download is installed only when its signature or its checksum is right.
- **From a script or an assistant**: `patchbreech home status`, `updates`,
  `check`, `install`, `programs`, `uninstall`, `rollback`, `history` and
  `schedule`, each with `--json`.
- The Windows program has its icon and says what it is under Details.
- **For the managed version as well**: a job no longer installs an update of
  Windows a second time while it waits for the restart that finishes it. The
  run says that it is installed already.
- The portal marks the vulnerabilities that attackers are known to use, by
  the list CISA publishes. They come first on the Vulnerabilities page, which
  has a filter for them, and the updates that fix them are marked **exploited
  in the wild** on the Patches page and on a device's page. The spreadsheet
  has a column for it, and the API answers `exploited` and takes
  `rated=exploited`. The portal fetches the whole list once a day and sends
  nothing about your devices; `--exploited-list` names a copy that you serve,
  or `none`.

## 26.12.14 - 2026-12-25

For programs and AI assistants. Nothing in the database changes.

- **The API describes itself.** `GET /api/v2/openapi.json` answers a
  description of the API in OpenAPI 3.1: every route with its parameters,
  the permission and level it needs, and the shapes of the answers. It is
  the same file as [docs/openapi.json](docs/openapi.json), every key may
  read it, and a test fails when a route, a permission or a field of the
  program and the description disagree.
- **`patchbreech mcp` lets an AI assistant use a portal.** It is a server
  of the Model Context Protocol on standard input and output, and a client
  of the API with an API key read from a file: what the key may not do,
  the portal refuses. It offers a tool for each read of the API, a page at
  a time, and for checking a device, installing, restarting, and making
  and running jobs; a tool that changes something says so. It answers both
  revisions of the protocol in use, 2026-07-28 and 2025-11-25, takes at
  most 120 calls a minute and follows no redirect, so that the key goes
  nowhere but the address given. [docs/MCP.md](docs/MCP.md) says how to
  give an assistant a key with the least it needs.
- The architecture document says what guards scanning over SSH and a
  gateway's tunnels against a quantum computer of later years: the
  machine's own OpenSSH, and the key exchange of the two ends.
- **An update that went part of the way says so.** winget offers
  PowerShell 7.7.1 over an older copy and can bring it only to 7.6.11,
  because PowerShell is an app package from 7.7 on. That was called
  failed. It is installed now, with the version that is on the machine
  and the one still offered, and when winget refuses the rest, what to
  do about it stands before winget's own words.
- After an install that winget calls failed, winget is asked what is on the
  machine, so that a program that is there at the version asked for is not
  told as unconfirmed.
- Not there yet: the protocol over HTTP, and a command-line client of the
  API for scripts.

## 26.12.13 - 2026-12-25

This version changes what the database keeps (schema step 21), and an agent
does less.

- **The checks of a machine's security settings are gone**, everywhere. An
  agent no longer makes them, and the portal has no Security settings page,
  no box for them on a device's page and no `/api/v2/security-settings`.
  What patchbreech says about security is what it can act on: which updates
  fix vulnerabilities and how those are rated, and what has reached the end
  of its support.
- Schema step 21 removes the results the portal kept, and every saved view
  and scheduled report of that page. A step is one way; back up before the
  move. A backup an earlier version made is still read, without those parts.
- An agent of an earlier version still reports to this portal; what it sends
  about security settings is not kept. A service installed with
  `--no-compliance` still starts, and the switch does nothing.
- `docs/SECURITY-AND-INVENTORY.md` is now
  `docs/VULNERABILITIES-AND-INVENTORY.md`.

## 26.12.12 - 2026-12-25

Nothing changes in what the database keeps.

- **A package name that a tool would read as something else is held back.**
  An update whose name or version begins with a dash, or holds a line's end
  or another character that cannot be seen, is shown with the reason and is
  given to no tool. Names come from whoever runs a repository or publishes a
  program, and the agent hands them to the machine's own tools with an
  administrator's rights.
- Tests now hold the program's connections to the post-quantum key exchange:
  the portal's, the agent's, the mail sender's and the database client's.
  Nothing changes in how they connect; a later change that dropped it would
  fail a test.
- At every push GitHub also runs the unit tests with Go's race detector,
  staticcheck and govulncheck, as built for Linux and for Windows.
  SECURITY.md says what each of them finds.
- Mended: two tests changed what another part of the program was still
  reading, and code that nothing called is gone.

## 26.12.11 - 2026-12-25

Nothing changes in what the database keeps.

- **Releases are signed**, with ML-DSA-65 (FIPS 204), a signature that a
  quantum computer is not known to break, and with Ed25519. An agent takes a
  new version of itself only when both hold against the keys in the program
  it runs. Before, it took the portal's word for it, so somebody who took
  over a portal could have handed every machine a program of their own. A
  version that is not signed is shown with the reason and is not installed.
- An agent of 26.12.10 or before takes this version as it took the others,
  and asks for signatures from then on.
- **If you build the programs yourself**, sign them with a key of your own and
  give your agents its public half with `--update-keys`: docs/INSTALL.md,
  "Signed updates".
- A release on GitHub carries `sha256sums.signed`, which covers every file,
  and `go run ./tools/sign check` checks a download against it.
- The programs can be built again from the source byte for byte.
- **Built with Go 1.27.5.** Go 1.27.2, which the versions before were built with,
  has eight known vulnerabilities in code that patchbreech uses: GO-2026-6809,
  6859, 7037, 7038, 7039, 7049, 7051 and 7052. By GO-2026-6859 a request could
  end a web server like the portal. Every release is checked for such from now
  on, before it is made.

## 26.12.10 - 2026-12-25

Nothing changes in what the database keeps.

- An agent that is a service of an OpenWrt device is the same device after a
  restart. Its identity was in a folder that OpenWrt holds in memory, so the
  portal lost the device each time. It is in `/etc/patchbreech` now, and the
  log stays in memory. An agent installed by an earlier version is installed
  again once, with a new token.
- It also comes back after a new release of OpenWrt was installed: the service
  and the identity are carried over, and the program is fetched again from the
  portal. docs/INSTALL.md says what that needs.
- Both are proved on an emulated router, not on one that can be held.
- A release of OpenWrt that was installed is no longer called failed when the
  router has no way out to the internet yet right after its restart. It is
  asked which release it runs.

## 26.12.9 - 2026-12-25

Nothing changes in what the database keeps.

- A new release of OpenWrt can be installed on a router, not only
  reported. An agent on another machine does it over SSH, with OpenWrt's
  own tool: the image is built with every package the router has, a copy of
  its settings is saved first, and the router is asked afterward which
  release it runs. Only a job or a policy that names the kind and may
  restart the router does it. Proved on an emulated router, not on one that
  can be held: docs/UPDATES.md says what it needs and what can go wrong.
- On OpenWrt from 25.12 on, the updates of its web interface were missing
  from the list, and those packages from the machine's programs: their
  versions end with a commit and no release number, which was not read.
- When a device cannot be reached over SSH, the reason ssh gave is shown.
  Until now it was only the number ssh ended with, which is the same for
  every reason.

## 26.12.8 - 2026-12-24

Nothing changes in what the database keeps.

- Each release is a container image too, `ghcr.io/skyn3t-lab/patchbreech`,
  for Intel and AMD and for ARM machines, built by GitHub from the release's
  own tag. `tools/docker/compose.yaml` starts a portal and its database from
  it; docs/INSTALL.md has the commands.
- Firmware and drivers of HP and Lenovo machines on Windows, through each
  maker's own tool where an administrator has put it: `hp-update` and
  `lenovo-update`. Only a job or a policy that names them installs any, one
  by one. Written from the makers' documents, and not proved on a real
  machine of theirs: docs/UPDATES.md says what that means and what is needed.
- The driver of NVIDIA's cards was installed by patchbreech on a real
  laptop, which found a fault: an agent started from PowerShell 7 could not
  check who signed a file on Windows, and so refused to install it. Any
  other work it does through Windows PowerShell could fail the same way.
  Mended for all of it.
- On Windows, the installer of a program from its maker's release page
  waited in a folder that people who sign in to the machine could add files
  to. It is now closed to them.
- The agent's own log says why an update was not installed. Until now only
  the portal did.
- An agent that looks after machines over SSH shows them, and its own, at
  once after it is enrolled. It read what every pending update of theirs
  fixes first, which took over a minute.
- The Windows program shows its name, its maker and its version in the
  file's details.

## 26.12.7 - 2026-12-24

Nothing changes in what the database keeps.

- On Windows, programs installed for one person are updated through the
  gateway as well. winget takes a gateway only where an administrator
  allows it, which was done account by account and could not be done by the
  people of a machine at all. An agent with a gateway now allows it for the
  machine by itself, with Microsoft's own policy, leaves a policy of yours
  as it is, and takes its own back when it has no gateway any more or is
  uninstalled. The command an administrator had to run is not needed now.
- Somebody Windows has set no winget up for was listed with nothing
  installed, and the updates found for them before were forgotten. Their
  programs are read from the registry now, and those updates stay.
- The Windows package puts its own program in place where one was installed
  another way, by the portal's line or by hand. Windows Installer kept that
  one, so an older version went on running as the service without a word.
- Proved on Windows Server 2025: programs installed for one person, for an
  account of the machine and for one of a domain, with nobody signed in.
- The portal's unit tests run on Windows as well as on Linux.

## 26.12.6 - 2026-12-24

Nothing changes in what this version does, or in what it keeps.

- The program's source is in packages now, one for each part: the agent, the
  portal, the kinds of update, the gateway and the rest are folders of their
  own under `internal/`, and `cmd/patchbreech` is the entry point alone. The
  README's table says where each thing is. Building it is the same command.
- The test of the PostgreSQL client, `tests/postgres.sh`, takes the test
  program of `internal/postgres`.
- The unit tests of the agent and of the kinds of update run on Windows as
  well as on Linux.

## 26.12.5 - 2026-12-24

This version changes what the database keeps (schema step 20) and adds to
what an agent does.

- What is out of date inside a running container can be updated there, by
  its own system's package manager, with a job that names the kind
  `container-packages`. The container is started again and has to stay up.
  It is a stopgap until the image is newer, and the container's page says
  so, and says when the patch is lost because the container was made again.
- A program from a release page can be held to its maker's key: the
  definition names the key and the file with the signature. Keys of
  minisign, keys in PEM (cosign, openssl) and keys of GnuPG are read. A
  signature of the list of sums is held against that list.
- It can be held to who signs it through Sigstore, mostly a workflow on
  GitHub, where the maker has no key. Trivy and sops are, among the
  definitions that are ready to use.
- An installer that needs a restart to finish counts as installed and waits
  for it, also when it says so with a status of its own.
- The driver of NVIDIA's GeForce cards on Windows has definitions that are
  ready to use.
- Eighteen programs for Linux have one too, among them
  the AWS CLI, the Bitwarden CLI, gitleaks, helm, k3s, kubectl, restic,
  runc, sops and Trivy.
- Those definitions reach further: a program that is only made smaller
  (`.gz`, `.bz2`), one program among several in a repository, an installer
  inside an archive, and the sum GitHub keeps of a file whose maker
  publishes none.
- Libraries compiled into the programs that run in a container are read:
  the modules of a Go program and what is packed in a jar or `.war` or
  named by a Java program's class path. Those with a
  published vulnerability that a newer version mends are listed with what
  is out of date inside. The open vulnerability database at `api.osv.dev`
  is asked for that, with the names and versions of the libraries and
  nothing else; `--osv ""` turns it off. A jar that does not say what it
  is is looked up by its checksum at `api.deps.dev`; `--jar-index ""`
  turns that off.
- Programs of the Microsoft Store are updated (the kind `msstore`), each by
  itself, for the whole machine and with nobody signed in. One that only
  somebody has is not given to everybody.
- After an update of a container the old image is removed only when it has no
  other name. One you had tagged to go back to was removed with it.
- An image that has only `microdnf` says what is out of date in it.
- A machine with virtual machines of VirtualBox is restarted too: they are
  shut down first and started again afterward, as those of VMware
  Workstation and libvirt are.
- A job that restarts a machine is no longer shown as failed when the scan at
  its end takes longer than the minute before the restart.
- Notes and headings no longer touch the box below them, on fifteen pages,
  and nothing is cut off at the edge of its box, on a phone either.

## 26.12.4 - 2026-12-24

This version changes what the database keeps (schema step 19) and adds to
what an agent reports and does.

- An agent updates itself. A portal that hands out the program offers its
  agents the newer one as an update of the kind `patchbreech`, which a job
  or a policy installs. The new program has to reach the portal within ten
  minutes, or the one before comes back and the update rests for a day.
  Proved on Linux and as a service on Windows, both ways.
- Programs that come from their maker's release page are updated (the kind
  `vendor-release`). Each is defined once, on the Vendor releases page:
  where it is, where its newest version is named, which file to take, the
  published sum or the Windows signer it is held to, and what proves that
  it works. What cannot be checked is not installed, and the program
  before comes back when the new one fails its proof.
- A Git checkout can follow a branch or a line of version tags (the kind
  `git`), named in Git's settings on the machine. Git runs as the owner of
  the checkout, without the repository's hooks, and a checkout with
  changes of its own is left alone with that reason.
- A container whose image was built on the machine is built again when the
  image its Dockerfile stands on has moved, for projects of Docker
  Compose. The old image and its tag come back when the new container does
  not prove itself. Until now such a container was only skipped.
- The Containers page says what is out of date inside each image: the
  packages of its system, and what pip, npm and gem call out of date. It
  is asked once a day in a container of its own, never in the one that
  runs. `--no-inside-updates` turns it off.
- An update can be held to what another device has: a name that never goes
  above the version of a package, or a container's tag, on a device you
  name. An agent that has to be no newer than its server is the case for
  it.
- A job or a policy can go in an order of tags. The devices of one tag
  begin when every device of the one before has finished cleanly.
- A machine and the virtual machines on it share one restart. In a run
  that covers both, the virtual machines install first and the machine is
  restarted once, for all of them.
- Package checks, under Jobs: a saved script that says whether something
  still holds runs whenever a package changes on a device, whatever
  changed it, and a second one can repair it.
- Firmware: through fwupd on Linux, and firmware and drivers through Dell
  Command | Update on Windows. Both are listed like any other update and
  installed only by a job or a policy that names the kind.
- The form of a job or a policy has every kind of update to tick, where it
  had five of them, and so has the form of a tag. Firmware and drivers stand
  apart there: they are installed only when they are ticked.

## 26.12.3 - 2026-12-24

This version changes what the database keeps (schema step 18) and adds to
what an agent does.

- On Windows, a program installed for one person is updated, whether that
  person is signed in or not. The agent runs winget as them, without their
  password and without an administrator's rights, finds what the system
  account does not see, and installs it (the kind `winget-user`). A
  packaged application, such as Windows Terminal or Teams, has its new
  version put on the machine at once; Windows moves a person's account to
  it only in a session of their own, so the agent does that as they sign
  in. Their programs are listed with the machine's software, with whose
  they are, and on the Not covered page when no source knows them.
- A container can follow version tags. With the label
  `patchbreech.follow=1.30` it moves to the newest tag of that line that
  is of the same sort and has an image for the machine, and the new tag is
  written into the compose file, or the project's `.env`, once the new
  container has proved itself. An update whose tag cannot be written there
  is listed with the reason and not done.
- A database in a container is never taken across a major version, by a
  version tag or by a moving one such as `latest`, which until now could
  do it. The newer version is listed, with the reason.
- The Held page, under Patches: names of updates that nothing installs, on
  every device, on the devices with one tag, or on one device. It holds for
  work that was queued before it as well, and what is held is kept from
  coming in with something else.
- A machine that runs virtual machines is restarted without cutting their
  power. A job's restart shuts them down from inside first, is called off
  when one stays up, and has them started again afterward, on Windows once
  the machine is done with its updates. For VMware Workstation, and for
  libvirt on Linux. Until now a restart from here cut their power.

## 26.12.2 - 2026-12-24

This version changes what the database keeps (schema step 17) and adds to
what an agent reports.

- On Windows, a program winget matches to none of its sources is found.
  `winget list` gives a program it cannot match an identifier of its own
  making and names no source for it; the agent reads that and marks each
  such program that is installed for the whole machine (`no_source` in
  its list of software). The Not covered page lists these with the files
  put on a Linux machine by hand, as known to no package manager, and
  says that winget matched it to no source. When winget could not search
  a source, or its listing names no source at all, nothing is marked,
  because then every program would look unknown. Proved on a Windows 11
  machine, where a scan as the system account marked the seven programs
  of 22 that winget itself lists without a source. Not there yet: a
  program installed for one person only, and a Microsoft Store
  application.
- A scan of OpenWrt says when a newer release of OpenWrt exists than the
  one the machine runs. The machine fetches the list OpenWrt publishes
  at `downloads.openwrt.org/.versions.json`: the newest release of its
  own series comes first, then the stable release. It is reported as one
  update of the kind `openwrt` that cannot be installed automatically,
  because a release is installed by writing a new image of the whole
  system, which is not done from here; the Not covered page lists it
  with that reason. A snapshot is measured against nothing, and a list
  that cannot be fetched is a kind that could not be checked.
- OpenWrt 24.10 and 25.12 are tested: on each an agent inside an OpenWrt
  system image installs a real update through a portal, with opkg on
  24.10 and with apk on 25.12, the release that changed package
  manager. That makes 39 tested releases.
- Mended: a machine that had just enrolled was a name and nothing else on
  the portal until the changelogs of its pending apt updates had been
  read, up to a minute and more when the site that has them is slow. Its
  first report no longer waits for them, and a second, with what the
  updates fix, follows within a few minutes. In between the machine takes
  the work it is given.
- What was put on a machine by hand is found on FreeBSD too: a scan of a
  FreeBSD 15.0 machine listed a file put into `/usr/local/bin` and none
  of the files there that a package owns.

## 26.12.1 - 2026-12-23

This version changes what the database keeps (schema step 16) and adds to
what an agent reports.

- What could not be checked is never said to be up to date. winget can
  fail to use a source, say next that nothing has an update, and end
  without an error; the scan took that for nothing pending. It now says
  that winget could not be checked, in winget's own words, and keeps the
  updates another source did list. A device on which some kind of update
  could not be checked is no longer counted or labeled as up to date, on
  the Dashboard, Devices and Patches pages, in the numbers kept of each
  day, in the tag for devices that are up to date and in the API, which
  names each kind and the reason. A job that could not check a kind of
  update it was to install ends as one a person has to look at.
- Old package lists are noticed. apt, dnf and yum can end without an
  error after passing over a source that did not answer, and winget can
  end well with an index months old. The agent refreshes each kind's list
  itself, at most every six hours and before a job installs, asks apt,
  dnf and yum so that a source passed over counts as an error, and reads
  the day winget's index was made out of the index. A kind whose list is
  too old is reported as one that could not be checked, the report says
  when each list is from, and `patchbreech scan --refresh` does the same
  by hand.
- Watchtower's labels are read. A container's `enable`, `monitor-only`
  and `scope` labels mean what patchbreech's own do. One with `no-pull`
  or a command around an update, which is not done here, is reported and
  not updated until `patchbreech.enable=true` is on it.
- The portal says when updating stops. It keeps since when a device no
  longer reports, since when a device could not check some kind of
  update, which updates have waited longer than anything that runs would
  leave them, and which policies are not doing their work (one that
  covers no device, one whose run was not approved in time, one whose
  last run timed out on every device). The Dashboard page counts each
  with a link to exactly those devices or policies, they are labeled
  where they are listed, and the API gives them.
- Mail when something stops. An account can ask on its own page to be
  told. The portal looks every ten minutes and sends one message when
  something has become news since that account was last told, never one
  a device, and never the same thing twice. Three settings under
  **Watching** say how long is too long: the days an update may wait (30;
  nought switches the rule off) and the hours a device may be silent or
  unable to check (24 each).
- A page for what nothing installs: **Not covered**, under Patches. It
  lists every pending update that no policy that is switched on would
  choose on its device, with the reason: on a device no policy covers,
  taken by no policy on its device, or cannot be installed
  automatically, with what the machine says of it. Each line says for
  how long and on how many devices, and the count leads to exactly
  those. The Dashboard page counts the devices, a device's own page says
  beside such an update why each policy leaves it, there is a
  spreadsheet, and the API gives the lines at `/api/v2/not-covered`. How
  long a policy waits and whether its run needs approval are left out:
  an update a policy will install in three days is covered.
- What was put on a machine by hand is found. A scan looks at what
  stands in `/usr/local/bin`, `/usr/local/sbin` and `/opt` and asks the
  machine's package manager who owns each (dpkg, rpm, apk, pacman, opkg,
  or pkg on FreeBSD). What nobody owns is reported as software of the
  kind `file`: its name is its path and its version the day it was last
  changed. The Not covered page lists these last, as known to no package
  manager. Inside a container nothing is looked for: what an image holds
  is the image's. Proved on Ubuntu, Debian, Alpine, Fedora, Rocky Linux, Amazon
  Linux, openSUSE, Arch Linux and OpenWrt; FreeBSD was not tried, and
  Windows is not built.
- Mended: the first report after an agent or its machine started named
  fewer security fixes and far fewer vulnerabilities than the report
  before it, because what an apt update fixes is read from changelogs
  for a minute a check and what had been read was kept in the program
  alone. The agent now keeps it in a file beside its identity, for its
  owner alone, for the thirty days it is good for.

## 26.12.0 - 2026-12-23

- Versions are named for when they were made: the year, the month and a
  count within the month, so this one, the first of December 2026, is
  26.12.0 and follows 0.76.0. Nothing reads a meaning into the numbers:
  whether a version changes what the database keeps or what an agent is
  sent is said in its entry here, as it always was.
- Several identity providers. A portal can have up to twenty, each its
  own button on the sign-in page. They are made on a page of their own,
  **Sign-in providers** under Admin, which says of each whether it can be
  used, what is missing if not, how many accounts are connected to it and
  the exact addresses to give the provider. An account can be connected
  to several, and its account page lists each with Connect or Disconnect.
- SAML 2.0, beside OpenID Connect. A SAML provider is given by the
  address of its metadata alone: the portal reads the provider's name,
  its sign-on address and its signing keys from it, and reads it again
  when the provider changes its key. The portal begins every sign-in (a
  sign-in begun at the provider is refused), sends its request by the
  HTTP Redirect binding and takes the answer by HTTP POST. It serves its
  own metadata at the address it gives as its entity ID.
- What the portal checks before it believes a SAML answer: success; the
  provider's name; that the answer and its assertion are for this
  portal's address and name and answer the request this same browser
  began; their times; exactly one assertion, signed itself or held in a
  signed response; and a persistent name for the person. Signatures are
  RSA with SHA-256 and a SHA-256 digest, checked against the keys in the
  provider's metadata and never against anything the answer says of its
  own key. Refused, each with a sentence that says what to set at the
  provider: an encrypted assertion, a name in a format that can change
  hands (an email address, a user name), a signature made with SHA-1.
- XML is read strictly, because every freedom there has been a way to
  have one document signed and another one read: a DOCTYPE, a processing
  instruction, an encoding other than UTF-8 and an ID that two elements
  carry are refused, and text that a comment divides is read whole. The
  portal's own exclusive canonicalization is held by a test to libxml2's.
- A provider's client secret is a file in a folder: the portal is
  started with `--sso-secrets <folder>` and each OpenID Connect provider
  names its file. The file is read at each sign-in, so a new secret takes
  no restart. `--sso-secret-file`, which 0.76.0 had for its one provider,
  is gone: put that secret in the folder under the name `sso`.
- The addresses a provider is given now carry the provider's ID:
  `/login/sso/<ID>/back` for OpenID Connect and `/login/sso/<ID>/acs`
  for SAML. A portal that 0.76.0 set up keeps its provider under the ID
  `sso`, so its redirect address at the provider becomes
  `/login/sso/sso/back`.
- Pointing a provider at another issuer or metadata address ends every
  account's connection to it, and removing a provider removes them: who
  a person is at one provider says nothing of who they are at another.
- The database moves to schema step 15: the providers and each
  account's connections, moved from the three settings and two columns
  0.76.0 kept them in. A step is one way; back up before the move.

## 0.76.0 - 2026-10-12

- Single sign-on. A portal can let people sign in through their
  organization's identity provider: any that speaks OpenID Connect. The
  Settings page takes the provider's issuer address, the portal's client
  ID there and the name for the button; the client secret is given in a
  file at the start, with `--sso-secret-file`. The sign-in page then has
  one more button, "Sign in with" and that name.
- An account is tied to the person by the provider's own lasting
  identifier for them, never by an email address, which a provider does
  not promise is theirs or stays theirs. So each person connects their
  account once, on their account page, while signed in with their
  password; from then on the button signs them in. They can disconnect
  there, and whoever manages accounts can disconnect anybody on the
  Accounts page, which marks each connected account.
- What the portal checks before it believes a provider: that the
  provider's own description names the issuer the settings do; the
  signature of the ID token against the provider's published keys (RS256
  alone; a token that names another way of signing, "none" among them, is
  refused); that the token is from that issuer, for this portal and
  nobody else, not expired, and the answer to the sign-in this browser
  started. A sign-in is answered once, within ten minutes, and only to
  the browser that began it. It uses the authorization code flow with a
  proof key, asks the provider for nothing but who the person is, and
  speaks to a provider over TLS only, unless it is on the same machine.
- A page that turns somebody away says why in words an engineer can act
  on: the provider names another issuer, the secret is not the one the
  provider has, the clock is wrong, no account is connected.
- Proved in a browser against Okta and against Microsoft Entra ID: an
  account connected, signed out, and signed in again with the one button,
  through each. The README says what each asks of whoever sets it up.
- Passwords, the second factor and the administrator token work as
  before, beside it. A sign-in through the provider is not asked for the
  portal's own code: the provider is where a second factor is asked for.
- The database moves to schema step 14: an account's provider and
  identifier. A step is one way; back up before the move.
- `tools/browser-test.sh` runs a check of all this in a real browser
  against a stand-in provider on another site, because what goes wrong
  here goes wrong only in a browser: a cookie that does not come back
  from another site, a form the content policy stops.

## 0.75.0 - 2026-10-10

- The reason shown for a held-back winget update was cut off before the
  command to run: the portal keeps 255 characters of such a reason and
  the sentence was 292. It is shorter now and arrives whole, and it says
  whose pin would hold a package back: the account the agent runs as.
- A reason that is cut says so: it ends with " ..." inside its limit. A
  test holds that every reason any kind of update can give for not being
  offered arrives whole.
- `tests/outcome-kinds.sh` has the kind apt. On Debian 13 through a real
  agent it proves a script that fails before the files go on and one
  that fails after, with the package dpkg left unpacked or
  half-configured then shown on its device as unfinished.

## 0.74.0 - 2026-10-10

- dnf and yum: the list of updates is read whole when dnf breaks a row
  in two. In every earlier version a row that dnf wrapped, which a long
  package name or version causes, ended the list there: every update
  after it was missing from the scan, and the device was counted by a
  short list. On the machine it was found on, 187 updates were reported
  where there are 290.
- No reader of a package manager's list stops at a line it does not
  know. pkg's list and dnf's trial of an install had the same weakness.
  A scan that met lines it could not read says so once in the agent's
  log, with the first of them.
- A failed install's reason carries the end of what the install printed,
  for every kind of update: cleaned of progress lines, with anything
  that looks like a secret hidden, and never the command line. The
  step's output on the job's page and in the API holds the whole of
  that end. Where the package manager says which package a line is
  about (apt, dnf, zypper, apk, pkg, pacman) the update carries its own
  lines, the package's script's words among them.
- An installed update whose install script reported an error says so
  beside it, and its step is not failed: dnf, zypper, pkg and pacman
  leave such a package installed.
- An install is run with both of its outputs on one pipe, so its lines
  keep the order they were written in.
- dnf and zypper installs run without their quiet option, which hid a
  script's own words.
- Alpine: a package apk marked as broken, after its script failed, is
  reported as one whose installation did not finish, with `apk fix`
  and its name, and a job records it failed.
- pacman: an upgrade that fails is not run a second time.
- `tests/outcome-kinds.sh` proves what a job records of a failing
  install through a real agent and portal for dnf, zypper, apk, pkg and
  pacman, as `tests/outcome.sh` does for apt.

## 0.73.0 - 2026-10-10

- An update that is no longer listed after its install reported a failure
  is not called installed. Where the kind can look at the machine (apt,
  dnf, yum, zypper, containers, winget's PowerShell module) it is
  recorded as installed or failed by what is there; where nothing can
  tell, it is unconfirmed, a state of its own. The job's page says what
  that means and what to do, and the Dashboard counts such updates apart
  from installed and failed, only when there is one.
- When apt leaves a package unfinished, the job's reason has dpkg's state
  for it, the words its install script printed and the command to run.
- On Debian and Ubuntu a package whose installation did not finish is
  reported as that, never as an update. The device's page names it with
  what to do, no job picks it, and the device is not counted as up to
  date while it has one. The database takes schema step 13.
- The API answers such packages under `unfinished_packages` on a device,
  apart from `updates`, with a count `unfinished` on every device; a
  job's items name the unconfirmed outcome.
- `tests/outcome.sh` proves all of this with real apt and a package whose
  install script fails.

## 0.72.0 - 2026-10-10

- winget on Windows 11 lost updates. winget shortens a long name in its
  listing, and every row after such a name was dropped. The listing is
  read by its columns now. On the machine it was found on, five updates
  are reported where three were.
- A winget update is recorded as installed only when the package is at
  that version afterward. In 0.69.0 to 0.71.0, on Windows Server, an
  install that Windows refused could be recorded as installed.
- From the system account winget installs for the whole machine, which is
  how a packaged application reaches every account.
- An update winget lists and its PowerShell module does not offer is
  shown as held back with the reason, so the machine is not called up to
  date.
- Two Windows updates that share a title are kept as two, each named with
  its article number.
- With several versions of a package installed, as with kernels, the
  installed version shown beside an update is the newest.
- On FreeBSD, the groups pkg prints before its list of upgrades are no
  longer read as updates of packages.
- `tools/packages.sh` signs each `.rpm` on Debian and Ubuntu too, where
  rpm is set to run a gpg2 that is not installed. Proved on Ubuntu 24.04.
- On the Dashboard, an answer the database gave in time is never
  discarded; the notices read right together; the vulnerabilities tile
  says when its count is one read earlier.

## 0.71.0 - 2026-10-09

- The fleet's Software page answers at any size. In 0.69.0 and 0.70.0 it
  counted, at every view, the devices behind each package from every
  pending update of the fleet, and with 10,000 devices and 3,000,000
  pending updates that took two minutes, so the page got no answer. It
  now asks only about the names it shows and reads the count the
  database keeps.
- A package whose updates go by more than one name shows each name with
  its own exact count and no number of its own.
- If the count cannot be read in time, the page shows the list without
  it and says so.
- A device's report is kept with each update once. One that names an
  update twice keeps the higher version, and the log says so.
- A yum update is counted for its package on the Software page.
- The Dashboard is served while the database is away or slow, with
  everything the portal holds and one line in place of the charts. In
  0.69.0 and 0.70.0 it answered with an error then.

## 0.70.0 - 2026-10-09

- On the Dashboard "reporting" means reporting now. A device that has
  stopped reporting is counted as that alone; it was also counted as up
  to date or as pending by its last report, however old. Devices,
  reporting, stopped and waiting for a first report add up, and each
  leads to its devices.
- The days kept before this version were counted the old way and are not
  rewritten. A range that holds days of both kinds says from which day.
- The API's overview counts the same devices, and says how many are
  reporting and how many wait for a first report.

## 0.69.0 - 2026-10-09

- Overview and Dashboards are one page, Dashboard: now, over time, what
  is pending, and by tag, in that order. Every count of devices on it
  leads to exactly those devices. The old addresses lead to the new one.
- A device that reported and went quiet is said one way everywhere:
  "stopped reporting".
- winget works on Windows Server: where winget cannot start from the
  system account, the agent asks through Microsoft's PowerShell module
  under PowerShell 7. Proved by installing two updates through a portal
  on Windows Server 2025.
- yum says which published vulnerabilities a pending update fixes and how
  their publisher rated them. Proved on Amazon Linux 2.
- The `.rpm` packages are signed when a key is given, and a repository of
  them tells dnf to check each package. Proved on Rocky Linux 9: a
  package changed after signing was refused.
- The Software pages show every pending update of a package, each chosen
  by itself, as two branches of one flatpak are. Not yet seen with a real
  flatpak; the query behind it ran on PostgreSQL.
- An agent's log holds the info and warning lines made during a scan or a
  job. They were dropped before, at every level but debug.
- `patchbreech scan` prints its report alone on standard output; what it
  logs goes to standard error.
- The API's activity record refuses a limit, a `since` or an `until` it
  cannot keep, where it answered as if none was given.

## 0.68.0 - 2026-10-09

- A signed repository of the Linux packages is proved: on Ubuntu 24.04
  with apt and Rocky Linux 9 with dnf, an index changed after it was
  signed was refused, and the package installed by name with nothing
  trusted unsigned. `tests/repository.sh` does both, with a key it makes
  for itself.

## 0.67.0 - 2026-10-09

- Mended: choosing one flatpak update installed every installed branch
  of that application or runtime. Each branch, and each architecture, is
  an update of its own now, named with its branch where more than one is
  installed, and installed by itself. Only the system-wide installation
  is looked at.
- The API's list of pending updates answers how many devices wait for
  each, in place of the devices, when asked with `devices=count`, as the
  list of vulnerabilities does.
- A winget that cannot start says why and what usually mends it, in
  place of a bare status.

## 0.66.0 - 2026-10-09

- Mended: an update that Windows had installed and was holding for a
  restart was counted as failed, because Windows Update goes on listing
  it until the machine has restarted. It is counted as installed, and the
  job's page says it is finished when the machine is restarted.
- Windows Server 2025 proved: a real update installed through a portal,
  the restart done from the portal, and Windows recording it installed.

## 0.65.0 - 2026-10-09

- A page takes the whole width of the window: nothing is kept blank at
  its sides, and the menu column is narrower. A long name in the menu
  takes a second line and is never cut.
- A repository of the Linux packages, for an organization to serve from a
  web server of its own and point apt and dnf at: `tools/repository.sh`
  builds both from a folder of packages, and signs them when it is given
  a key. Proved unsigned on Ubuntu 24.04 and Rocky Linux 9.
- The API's list of vulnerabilities answers how many devices wait for
  each fix, in place of the devices, when asked with `devices=count`.

## 0.64.0 - 2026-10-09

- Mended: a pending update of an extension of a flatpak runtime was not
  seen, because flatpak leaves those out of its lists unless asked for
  all. Found and proved on Rocky Linux 9, where flatpak now also has a
  real update installed through a portal. Container updates were proved
  on Rocky Linux 9's Docker engine as well.
- Twenty-five places where the README and the documents said what the
  program does not do are corrected, after a read of every line against
  the code. Among them: the API does answer for the security settings,
  devices without an agent are scanned for nine kinds of update and not
  two, `rated=high` was an example that finds nothing, and the design
  document described policies the program never had.

## 0.63.0 - 2026-10-09

- yum, for Amazon Linux 2 and the other systems of Red Hat's family from
  before dnf. Proved by installing a real update through a portal on
  Amazon Linux 2.

## 0.62.0 - 2026-10-09

- An agent for macOS, built and not yet proved on a Mac: macOS's own
  updates (softwareupdate) and Homebrew's formulae and casks, a service
  of launchd, the programs for Intel and Apple-silicon Macs handed out by
  a portal and attached to a release, and `/install.sh` taking a Mac.
  Neither kind of update is counted among the kinds that work until one
  has installed an update on a real Mac.

## 0.61.0 - 2026-10-09

- Logs are kept for thirty days unless set otherwise, where it was
  ninety. A portal whose setting was never changed keeps thirty from its
  next start, and deletes the older days then. The Settings page sets how
  long, and how much the portal and the agents write out (debug, info,
  warn or error).
- A fault can be found from the log alone. A program that ends in a
  fault of its own keeps what it said in `<part>-fault.log`, and its next
  start says so. A fault inside one request is in the portal's log with
  where it happened, and the person asking is shown the request's name.
  Every request has a name, in the `X-Request-Id` header and on its line
  in the log. A web server's own complaints are in the log. An agent's
  lines about a job carry the job's ID.
- Proxmox VE 9 proved: an update from Proxmox's own repository installed
  through a portal.
- A test holds the flags the documents name to the flags the program has.

## 0.60.0 - 2026-10-09

- Amazon Linux 2023: the agent asks dnf for the latest release, as the
  system's publisher documents, because a machine there is held to the
  release it was installed from and shows no update otherwise. A machine
  whose administrator chose a release in `/etc/dnf/vars/releasever` is
  left to that choice.
- Fourteen more systems proved by installing a real update through a
  portal: Red Hat Enterprise Linux 8 and 9, CentOS Stream 9, Oracle Linux
  8 and 9, Amazon Linux 2023, Mageia 9, SUSE Linux Enterprise 15 SP5,
  openSUSE Tumbleweed, Debian 11 and 13, Ubuntu 20.04 and 22.04, and
  Manjaro. `docs/FEATURES.md` says how each was proved.
- This changelog, and releases on GitHub that carry the programs, the
  Linux packages, the Windows installer and their SHA-256 sums.
- `tools/msi.sh` takes a program that is built already, as
  `tools/packages.sh` does.

## 0.59.0 - 2026-10-09

- Linux packages of the agent, a `.deb` and an `.rpm` for amd64 and
  arm64, built by `tools/packages.sh`. Installed where the settings and a
  token already are, a package starts the agent, which enrolls the
  machine.

## 0.58.0 - 2026-10-09

- The portal hands out its own program (`--programs`), with its SHA-256
  sums and the scripts `/install.sh` and `/install.ps1`: one line installs
  an agent on a machine that has nothing yet.

## 0.57.0 - 2026-10-09

- A token that enrolls many machines, made for a number of machines and a
  length of time, with tags for each machine it enrolls; tokens in force
  are listed and can be withdrawn.
- Schema step 12. A portal from before it cannot use the database after.

## 0.56.0 - 2026-10-09

- `patchbreech install agent|gateway|portal` makes a service of the
  machine's own service manager: systemd, OpenRC, procd, FreeBSD's rc.d
  and the Windows service control manager.
- The parts run as a Windows service.
- A Windows installer package of the agent, built by `tools/msi.sh`.

## 0.55.0 - 2026-10-09

- The menu has nine entries and is never scrolled; a part's pages are
  tabs. Every page keeps its address.
- American spelling throughout. What was typed, sent or stored under the
  earlier spelling is still read.

## 0.54.0 - 2026-10-09

- Devices and tags are chosen and counted the same way at every size of
  fleet: one picker, and counts that lead to the devices.
- Ten more systems in the test of the Linux families.

## 0.53.0 - 2026-10-09

- Nothing reads every device's list of pending updates to answer a page:
  the vulnerabilities' spreadsheet, the API's list of vulnerabilities and
  the Software page's counts are answered by the database.

## 0.52.0 - 2026-10-09

- A count of devices is a link to exactly those devices.
- The Vulnerabilities page is read from the database.

## 0.51.0 - 2026-10-09

- A change the database refused no longer makes the portal read its whole
  state back when it can prove nothing else was written.
- The database counts the vulnerabilities with a fix waiting.

## 0.50.0 - 2026-10-09

- The Dashboards page: patched over time, time to patch, exposure, work
  done and the fleet, over 30, 90 or 365 days, from a number the portal
  keeps for each day. Schema step 11.

## 0.49.0 - 2026-10-08

- The database counts what a policy that chooses by name, leaves names
  out or waits some days would install. Schema step 10.

## 0.48.1 - 2026-10-08

- Mended: a spreadsheet that took longer than a minute to make was cut
  off.

## 0.48.0 - 2026-10-08

- A device's list of pending updates is kept in the database alone, which
  cut the memory a portal holds for 2000 devices from 578 MB to 44 MB.
  Schema step 9.

## 0.47.1 - 2026-10-08

- Mended: a gateway whose cache could not be written to cut the download
  off. The file is now delivered whole and not kept.

## 0.47.0 - 2026-10-08

- An agent checks that it can keep its identity before it spends its
  token; keeps a result the portal has not taken until it has; and says
  at its next start what a job it was killed in the middle of came to.
- A portal whose database is full waits before trying again, and says
  that it cannot save.
- A log file that cannot be written to is said to be so.

## 0.46.1 - 2026-10-08

- Built with Go 1.27.2, named in `go.mod` and in the Dockerfile.

## 0.46.0 - 2026-10-08

- A secret typed into the command that starts the program is refused,
  with the name of the flag that takes a file.
- A run that waits for its device says when the device last asked for
  work.

## 0.45.0 - 2026-10-08

- Packages from both angles: on a device, everything installed with the
  update that waits for each; across the fleet, on how many devices an
  update of a package waits, with a job for all of them.

## 0.44.0 - 2026-10-08

- The portal sends mail through a server you name, and a report made on a
  schedule can mail its owner that it is ready. Schema step 8.

## 0.43.0 - 2026-10-08

- Every secret is given the same way, in a file; `--enroll-file -` reads
  an agent's token from standard input.

## 0.42.0 - 2026-10-08

- A device is removed altogether thirty days after its access was ended,
  a rule on the Settings page. Schema step 7.

## 0.41.1 - 2026-10-08

- A portal heeds the memory limit of the container or service it runs in.

## 0.41.0 - 2026-10-08

- Reports made on a schedule, the End of support page and the Software
  rules page. Schema steps 4 to 6.

## 0.40.0 - 2026-10-08

- Lists are read a page at a time, the Devices page works on many devices
  at once, a tag's name can carry a group, and a narrowed page is saved
  as a view. Schema steps 2 and 3.

## 0.39.0 - 2026-10-08

- Spreadsheets of the Devices page and of every filtered list, a searched
  activity record and Logs page, rules for cleaning up on the Settings
  page, and `portal new-admin-token` for a lost administrator token.

## 0.38.0 - 2026-10-07

- The portal keeps its state in PostgreSQL, backs it up and restores it
  with its own commands, and reads a data folder from an earlier version
  in once.
- The Security settings page and the Containers page.

## 0.37.0 - 2026-10-07

- Roles an administrator makes, each a level in every area of the portal.

## 0.36.0 - 2026-10-07

- An API key has a level in each of ten areas, for every device, tagged
  devices or chosen ones, with a last day.

## 0.35.0 - 2026-10-07

- On Windows, the mark for what installing an update takes follows
  Windows Update's own record, and an agent behind a gateway hands it to
  winget.

## 0.34.0 - 2026-10-07

- What pending pacman updates fix, from Arch's security tracker.
- An RPM's epoch in the inventory.

## 0.33.0 - 2026-10-07

- Security settings checked on Windows (46 checks) and FreeBSD (50),
  beside the 56 for Linux.
- API keys made with a scope.

## 0.32.0 - 2026-10-07

- Ten color themes, each dark and light.
- An agent reads what is installed inside every running container.

## 0.31.0 - 2026-10-07

- The gateway is also a mirror for container registries.
- 56 security settings checked on every scan of a Linux machine.
- The first version with a tag. What came before it is in the history:
  the standalone container updater, the portal and the agent, jobs,
  scripts and tags, Windows Update and winget, devices without an agent,
  the gateway, the inventory, the API and the Vulnerabilities page.
