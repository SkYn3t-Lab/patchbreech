# Changelog

What each version of patchbreech added, changed or mended, newest first.
The version at the top is the one the program in this tree says it is; a
test fails when the two disagree. A version's entry is also the text of
its release on GitHub.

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
