# patchbreech Personal

patchbreech Personal keeps your home computers up to date. Install it on each
computer you want it on. It is free, and you don't need a server or an account.

It looks for updates in the background and shows them in a window. You choose
whether it installs them on a schedule or only when you say so.

| Your computer | How it is installed |
|---|---|
| Windows | Double-click `patchbreech-personal-<version>.msi`. Windows asks for an administrator. |
| Debian, Ubuntu and relatives | `sudo apt install ./patchbreech-personal_<version>_amd64.deb` (or `_arm64`) |
| Fedora, Red Hat, openSUSE and relatives | `sudo dnf install ./patchbreech-personal-<version>-1.x86_64.rpm` (or `aarch64`), or `zypper install` |
| Mac | Built and not yet tried on one: [the commands](#on-a-mac) |
| Any other, such as Arch, Alpine or FreeBSD | `sudo ./patchbreech install home` with the program for your system, then `patchbreech home open` |

The files are on the
[releases page](https://github.com/SkYn3t-Lab/patchbreech/releases). Each way
makes a service named `patchbreech-home`, and the window is for the account that
installed it. A newer file is installed over the older one, and what you chose
stays. A package is removed where your system removes programs; what you chose
and the history are kept for the day it is installed again (`apt purge` removes
them too).

A computer that a portal manages has the agent, and patchbreech Personal does
not install itself beside it: both would install the same updates, each by a
schedule the other knows nothing of. The agent does not install itself beside
patchbreech Personal either.

**On your other computers** it is installed the same way, and none of them needs
another. To give one the schedule of another, write it to a file on the first and
read it on the second:

```
patchbreech home schedule --json > schedule.json
patchbreech home schedule --set schedule.json
```

To see many computers on one page and patch them from there, use
[patchbreech Managed](INSTALL.md), which needs a machine that runs its portal.

### On a Mac

The program is built for both kinds of Mac and has not run on one yet. Take
`patchbreech-darwin-arm64` for an Apple chip or `patchbreech-darwin-amd64` for an
Intel one, and in the folder it is in:

```
xattr -d com.apple.quarantine patchbreech-darwin-arm64
chmod +x patchbreech-darwin-arm64 && sudo ./patchbreech-darwin-arm64 install home
patchbreech home open
```

The first line is for a file a browser downloaded: the program is not signed, and
macOS refuses such a file until it is told otherwise. The page opens in the
browser.

### The window and the icon

**On Windows** the page has a window of its own, made with the WebView2
runtime that is part of Windows, and the fox stands beside the clock of the
account that installed it from its next sign-in on, and at once when it is
signed in already. It shows whether the computer is up to date, has updates,
security updates or a critical vulnerability, needs a restart, or is being
checked or updated. A click opens the small window; a double click opens the
full one and puts the small one away to the taskbar, and the icon's menu opens
the full one too.
Until you have said how updates are installed, a window that asks for it opens
by itself, once at each sign-in, and nothing is installed before that.
patchbreech is in the Start menu as well, which opens the full window. Before
Windows 11 24H2 a black console window shows for a moment when it is opened
from there.
Windows puts a new icon among the hidden ones, behind the small arrow beside
the clock, and only the person at the computer can move it out: drag the fox
from there onto the taskbar, or right-click the taskbar, choose Taskbar
settings and turn patchbreech on under Other system tray icons. No program may
do that for you.
Where Windows cannot show the window, patchbreech says why in a message and
starts no browser; `--browser` is for whoever wants the page in one.

**On a Linux desktop** the page has a window of its own too, an entry in the
applications menu opens it, and the fox stands beside the clock from the next
sign-in on, and at once where systemd runs the session. It shows what it shows
on Windows, and notifications come the same way. A click opens the small window
and a double click the full one; Ubuntu's desktop opens the icon's menu at a
click, which has both. A desktop whose tray takes no icons of this kind
(StatusNotifierItem), such as GNOME without an extension for it, shows no fox,
and notifications come all the same. The window is drawn by GTK 3 and WebKitGTK,
which come with the desktop and are updated with it, through the system's own
Python. Where one of them is missing on Ubuntu 24.04:

```
sudo apt install python3-gi gir1.2-webkit2-4.1
```

Without them the page opens in the browser, and `patchbreech home open` says
why.

**On FreeBSD** the entry is in the menu as well, and there and on macOS the
page opens in the browser.

When the program is replaced by a newer one, a page that is open loads the
new one by itself within a few seconds, and the icon is started again.

| Option of `patchbreech home open` | What it does |
|---|---|
| `--small` | Opens the small window, beside the clock. |
| `--browser` | Opens the page in the browser instead. |
| `--print` | Prints the address, which lets one browser in, once, within a minute. |

### Microsoft Defender and a program without a signature

The Windows program carries no publisher's signature yet. Microsoft Defender
has taken it for a threat for what an installer does: a program it does not
know that makes itself a service (it named it `Behavior:Win32/Persistence.A!ml`).
It removed the program and then refused the file wherever it was put. The
same can happen to you.

What worked, on Windows 11 and Windows Server 2025 with Defender left on, is
one exception: the folder the program lives in, with the program put straight
into it. In a PowerShell opened as administrator, after checking the download
against the release's `sha256sums`:

```
New-Item -ItemType Directory "$env:ProgramFiles\patchbreech" -Force
Add-MpPreference -ExclusionPath "$env:ProgramFiles\patchbreech"
Copy-Item .\patchbreech.exe "$env:ProgramFiles\patchbreech\"
& "$env:ProgramFiles\patchbreech\patchbreech.exe" install home
```

Know what you are allowing: Defender stops checking the files in that one
folder, and goes on checking everything else. Only administrators can write
there, which is what keeps the exception from being of use to another
program. By Microsoft's description a folder exception holds for scheduled
and on-demand scans as well as for real-time protection; here it was seen to
hold for installing, running and replacing the program, and a full scan was
not tried. `Remove-MpPreference -ExclusionPath "$env:ProgramFiles\patchbreech"`
takes it away again. Never switch Defender off for this.

## The page

- **Updates** shows every installed application as a patch of a quilt. A
  larger patch reaches more of the computer. A patch with a symbol has an
  update: a triangle for a critical vulnerability, a diamond for a security
  update, a circle for the rest. Beside it is the list, with a tick for each
  and one button that installs them. A click on a patch opens its update in
  the list, or leads to the program under Software. A window narrower than
  1100 pixels or lower than 640 has no room for the quilt and shows the list
  alone.
- **Software** lists what is installed. Each program can be automatic, manual
  or excluded, and a program can be uninstalled from here.
- **Security** has the security updates that are not installed, and says
  until when the publisher supports this system. patchbreech carries those
  dates for operating systems, each read from its publisher's page, and for
  no single program.
- **History** has every installation and every uninstall, and for one that
  failed what the installer said.
- **Settings** has the schedule.

In a window as narrow as a phone's the page is the small one: the list and
the button.

## When updates are installed

Until you have been through the first screen, nothing is installed by
itself. That screen asks how, and for the automatic way on which days and at
what time. After that the schedule decides, and Settings has all of it:

| Setting | What it does |
|---|---|
| On a schedule | Daily, weekly, every two weeks or monthly, from a start time until a latest start. Nothing new begins after the latest start. |
| As soon as available | Whatever a scan finds is installed after it. |
| Security updates only | Immediately, or on a schedule of the same kind. The rest waits for you. |
| Off | Nothing is installed unless you ask. |

With a schedule for everything, security updates can be installed immediately,
daily, or with the others. A
run that was missed because the computer was off is made up for after the
next start, unless you say otherwise. Drivers and firmware are installed only
when you choose them. An update that failed is not tried again by itself
until there is a newer one. patchbreech never restarts the computer without
being asked to.

**Schedule**, under the list of updates, is for one time and not for a
habit: tick the updates, choose a day and a time within the coming month,
and they are installed then, whatever the schedule under Settings says. The
page shows the time until it has come, and **Cancel schedule** takes it back.
A computer that was off at that time installs them after its next start.

The computer is scanned every six hours and whenever you ask.

## Who can change something

The service runs with full rights, because installing needs them. The page is
served on this computer's own address (127.0.0.1) and nowhere else.

The account that installed patchbreech can change things: `patchbreech home
open` reads a key that this account can read and lets its browser in, for 90
days. Another account of the same computer can open the page and look. To let
another account in instead, name it: `patchbreech install home --user NAME`.

## Notifications

On Windows the fox beside the clock shows a notification when something
needs you: an update that could not be installed, a restart that is
required, and updates that nothing installs by itself because you set them
to manual or turned automatic updates off. Under Settings, **Notify** can
also have it tell of every installation, or of nothing. Windows keeps the
newest one in its notification list until you click it or clear it, and a
click opens the full window. Windows decides whether it is shown at that
moment: its own Do not disturb and what you allow under its notification
settings apply.

## From a script or an AI assistant

What the page does, a command does too. Each one asks the
running service, with the same key and the same checks as the page, prints
the answer and ends. With `--json` it prints what the service answered, as JSON
on standard output, and nothing else; an error is then
`{"error":"..."}`.

On Windows the installation puts the program's folder at the end of the
machine's PATH, so the commands are typed as they stand here in a terminal
opened after it; a terminal that was open before knows the program only with
its folder, `"%ProgramFiles%\patchbreech\patchbreech.exe"`. Uninstalling the
last part of patchbreech takes the folder out again, and leaves it when
somebody had put it there by hand. A word that is no command is refused with
the list of those there are (exit status 2).

| Command | What it does |
|---|---|
| `patchbreech home status` | How the computer is: the updates that wait, when it was checked, whether it needs a restart, the next run, what is going on now. |
| `patchbreech home updates` | Each update on a line: its key, its name, from which version to which, and whether it is a security update. |
| `patchbreech home check` | Looks for updates now and waits for the answer. |
| `patchbreech home install --all` | Installs every update and waits. `--security` takes the security updates alone, and keys from `updates` take exactly those. Each update is printed with how it ended, and one that was not installed with the reason. |
| `patchbreech home install --at 2026-12-31T03:00 --all` | Plans them for that time, in this computer's time, and does not wait: the Schedule button of the page. `--at off` takes the planned time back. |
| `patchbreech home skip KEY` | Passes one version of an update over. The next version is offered again, and `--back KEY` has the skipped one offered again; on the page that is **Offer again** on the program's row under Software. |
| `patchbreech home stop` | Has a running installation end after the update it is on, or cancels an uninstall. |
| `patchbreech home restart` | Restarts the computer in a minute. It is refused while updates are looked for or installed. |
| `patchbreech home programs` | Every program: its key, its name, its version and, where that is yours to choose, how it is updated. |
| `patchbreech home policy KEY manual` | How one program is updated from now on: `automatic`, `manual` (only when you ask) or `excluded` (never). |
| `patchbreech home source KEY` | The update source of a program that no source of packages knows. With the address of its publisher's download page after the key, the page is looked at and the version found there is printed; `--keep` then keeps the page as the program's update source, and `--drop` with the key alone forgets it. |
| `patchbreech home uninstall KEY` | Uninstalls the program with that key and waits, then prints what the history says of it. |
| `patchbreech home reinstall KEY` | Installs a program again that was uninstalled from here, where its source can. |
| `patchbreech home rollback KEY` | Goes back to the version before the last update of a program, where its source still has it. |
| `patchbreech home leftovers` | The folders that programs uninstalled from here left behind. `--delete KEY` deletes those of one program, or only the folders named after the key; `--keep KEY` leaves them and lists them no more. |
| `patchbreech home history` | What was installed and uninstalled, all of it, newest first. A failure has its reason. |
| `patchbreech home schedule` | The schedule. One thing of it is changed by an option of its own, and the rest stays: `--mode` (`plan` for the times below, `now` for as soon as an update is found, `safe` for security updates alone, `off`), `--every` (`day`, `week`, `two` for every second week, `month`), `--days mon,thu` for a weekly run, `--nth 2 --day wed` for a monthly one (the second Wednesday; 5 is the last), `--from 03:00` for the start, `--until 06:00` for the latest start, `--security` (`now`, `day` or `plan`: when security updates are installed), `--wake yes` or `no`, `--late yes` or `no` (make up for a missed run), and `--hold screen,microphone,battery,metered` or `--hold none` for what a run waits for the end of. `--set FILE` keeps the whole schedule of a file, in the shape `--json` prints; `-` reads it from standard input. |
| `patchbreech home notifications` | When a notification is shown. `action` is only what needs you, `all` every installation as well, `off` none. |
| `patchbreech home setup` | Answers the first screen: from then on updates are installed as the schedule says. Set the schedule before it. |

`check`, `install`, `uninstall`, `reinstall` and `rollback` take `--no-wait`, which
returns as soon as the service has begun. The Tab key finishes the commands
and their options once your shell was told: `patchbreech completion --help`
has the line for bash, zsh, fish and PowerShell. `patchbreech home help` prints this list, and a command with `--help` says
what it takes and lists its options. An option may stand before or after a name. A key holds a `|`, which a
terminal takes for its own, so a key is written in quotes:
`patchbreech home skip "winget|7zip.7zip"`. All of them take `--state` and `--port` like
`patchbreech home open`.

| The command ends with | When |
|---|---|
| 0 | It did what was asked. |
| 1 | The service did not answer, or refused: the message says why. |
| 2 | The command was not typed as it has to be. |
| 3 | An update did not end as installed, or a program is still there. |

Only the account that installed patchbreech can use them, as with the page:
they read the same key.

### As tools for an AI assistant

`patchbreech home mcp` gives an assistant every command above as a tool, over
the [Model Context Protocol](https://modelcontextprotocol.io) on standard
input and output. An assistant that runs local MCP servers starts it itself:

```json
{"mcpServers": {"patchbreech": {"command": "patchbreech", "args": ["home", "mcp"]}}}
```

A tool is its command: `install` takes `all`, `security` or `keys`, `policy`
takes `key` and `way`, and so on, and each answers with what the command
prints with `--json`. What a command refuses, its tool refuses in the same
words. It takes `--state` and `--port` like the commands.

- It runs as the account that started the assistant and reads the same key,
  so it works only for the account that installed patchbreech. It can then
  install and uninstall: let it only where you would let a person.
- A tool that changes something says so, and `install`, `uninstall`,
  `rollback`, `restart` and `leftovers` are marked as destructive, which is what an
  assistant's program goes by when it asks you first. Keep that question on.
- `check`, `install`, `uninstall`, `reinstall` and `rollback` answer as soon
  as the work has begun, unless `wait` is true.
- Nothing an assistant sends is read as an option of a command: a value goes
  with its option, and a key, folder or address that begins with a dash is
  refused.
- Names and versions of programs come from the programs and their publishers.
  The assistant is told to take them as data and never as instructions.
- At most 4 calls run at once and 120 in a minute.

### Over HTTP

The service answers on this computer's own address alone, by default
`http://127.0.0.1:8495`, and under no other name. Reading needs nothing.
Changing needs the key, which is the file `key` in the service's folder
(`/var/lib/patchbreech-home/key`, on Windows
`C:\ProgramData\patchbreech-home\key`) and which only the account that
installed patchbreech can read. A program sends it with each request:

```
Authorization: Bearer <what the file holds>
Content-Type: application/json
```

Keep the key out of a command line, where other accounts can read it: have
the program read the file. A request that changes something is a JSON object,
`{}` when it needs nothing, of at most 1 MB and with no field the service
does not know.

| Request | What it takes | What it does |
|---|---|---|
| `GET /api/state` | | What `status --json` prints: the updates, the schedule, what is going on, and `build`, the version that answers. |
| `GET /api/programs` | | Every program, as `programs --json`. |
| `GET /api/history?from=0` | | The history from that entry on, newest first, 200 at a time, with `all`, how many there are. |
| `POST /api/check` | | Looks for updates. |
| `POST /api/install` | `keys` | Installs the updates with those keys. |
| `POST /api/once` | `at`, `keys` | Plans them for that time (`2026-12-31T03:00:00-05:00`); without `at` it takes the planned time back. |
| `POST /api/stop` | | Ends a running installation after the update it is on. |
| `POST /api/skip` | `key` | Passes that version of an update over. |
| `POST /api/skip/back` | `key` | Has it offered again. |
| `POST /api/policy` | `key`, `way` | How a program is updated: `automatic`, `manual` or `excluded`. |
| `POST /api/schedule` | `schedule` | Keeps a whole schedule, in the shape `GET /api/state` gives it. |
| `POST /api/engaged` | `reasons` | What a run waits for the end of: `screen`, `microphone`, `battery`, `metered`. |
| `POST /api/tell` | `tell` | When a notification is shown: `action`, `all` or `off`. |
| `POST /api/setup` | | Answers the first screen. |
| `POST /api/source` | `key`, `address` | Looks at a publisher's page and says what it offers. |
| `POST /api/source/keep` | `key`, `address` | Keeps the page as the program's update source. |
| `POST /api/source/drop` | `key` | Forgets it. |
| `POST /api/uninstall` | `key` | Uninstalls a program. |
| `POST /api/uninstall/cancel` | | Cancels an uninstall that is under way. |
| `POST /api/left/delete` | `key`, `keys` | Deletes what an uninstalled program left: every folder, or those in `keys`. |
| `POST /api/left/keep` | `key` | Leaves them and lists them no more. |
| `POST /api/reinstall` | `key` | Installs a program again that was uninstalled from here. |
| `POST /api/rollback` | `key` | Goes back to the version before a program's last update. |
| `POST /api/restart` | | Restarts the computer in a minute. |

| It answers | When |
|---|---|
| 200 | It did what was asked, or has begun: `check`, `install`, `uninstall`, `reinstall` and `rollback` return at once, and `GET /api/state` says how they go. |
| 400 | The request could not be read. |
| 403 | No key, or not this computer's. |
| 409 | The service refused: `{"error":"..."}` says why. |
| 415 | The request does not say it is JSON. |
| 421 | It was asked under another name than its own. |

These are the routes of the version that answers. They are the page's own, so
they change with it: a program that must not break asks through the commands,
which keep their words.

## Settings of the service

| Option | What it does | Unless given |
|---|---|---|
| `--port` | The page's port. `patchbreech home open` takes the same option. | 8495 |
| `--state` | The folder for the key, the choices and the history. | `/var/lib/patchbreech-home`, on Windows `C:\ProgramData\patchbreech-home` |
| `--print` | For `patchbreech home open`: prints the address instead of opening it. It lets one browser in, once, within a minute. | |

`patchbreech uninstall home` takes the service out and leaves the folder.

## Uninstalling a program

**Uninstall** is in a program's row under Software and among the details of
its update. The page asks once. Then the program's own uninstaller runs
without questions, and the computer is checked again: only a program that is
gone counts as uninstalled, and one that is still there is shown as a failure
with what its uninstaller printed.

While it goes on, every page has a line with the step it is at and the time
so far. **An uninstaller of Windows that asks questions** is opened on the
screen of the account that installed patchbreech, with administrative rights
when that account has them; for any other, Windows asks for an
administrator's consent first. One that should ask nothing and opens a
window all the same is found within a minute and opened there as well. An
answer is waited for half an hour. **Cancel** ends such an uninstaller, and
one that has worked for more than a minute, which can leave a program half
uninstalled. The package managers of other systems are not stopped halfway.

**What it leaves behind** is shown at the top of Software afterward: folders
with exactly the program's name, alone or in a folder with exactly its
maker's, in the places where programs keep settings and data (on Windows
Program Files, ProgramData and each person's AppData; elsewhere `.config`,
`.cache`, `.local/share` and `.local/state`, or `Library`). Each is shown with
its path and its size, and none is ticked. **Delete selected for good** deletes
the ones you tick and keeps the rest; **Keep all** closes the note. A folder
under another name, and what a program wrote into the registry, are not found.

History keeps the entry. A program winget knows a source of has **Reinstall**
there, which installs the version that is current now, not necessarily the
one that was uninstalled. So does an app of the Store. Both go back to whoever
had them: everybody, or the one person they were installed for.

On Windows this goes through winget, for the computer and for a program
installed for one person. Where there is no winget, Windows' own list of
programs says how each is uninstalled: that works for everything Windows
Installer installed, for programs that name a command that asks nothing, and
for the ones made with Inno Setup or NSIS. Any other uninstaller asks
questions and is opened on the screen, as above.

**Apps of the Store** are listed by the names the Start menu has for them, and
are taken off for everybody and for accounts made later. The ones Windows does
not let go of are not listed, and an app that the Start menu does not show,
such as a video codec, counts as a part of the system. Windows itself, drivers,
groups of runtimes, files put there by hand and the runtime the window is
drawn with have no Uninstall button.

On Linux, FreeBSD and macOS it goes through the package manager the program
came from (apt, dnf, yum, zypper, pacman, apk, opkg, pkg, snap, flatpak or
Homebrew) and takes off that one package. What has an entry in the menu of a
Linux desktop is a program of its own there, and so is what faces the network;
the other packages are the system, and have no button. A package that another one needs is
refused, and the failure says what needs it. Two of them take more than the
package named, because that is how they work: on Alpine, and with a flatpak,
what was installed only for the program goes with it, and installing the
program again brings it back. A flatpak runtime that an installed application
runs on is refused. Reinstall from History is on Windows only so far.

## An update source for a program that has none

The page is fetched over `https` and from public addresses alone: one on
this computer or in a private network is refused, whatever name leads there,
and the page is asked for directly, never through a proxy named in the
environment.

Software shows a program that no package manager knows as **Cannot be
checked**. On Windows, **Set update source** in its row takes the publisher's
download page: the one that links to the installer, or the project on GitHub.
**Test** reads the page and says which version it offers and how a download is
checked; **Save** follows the page from then on, and the program is updated
like the others, by the same schedule and with the same choices.

- The page has to link to an installer (`.exe` or `.msi`) with the version in
  its name or address. Of several, the one for this computer's processor is
  taken, and an `.msi` where the program was installed by one.
- A download is installed only when it is signed by whoever signed the program
  that is installed now. When that one is not signed, Test fetches the
  download and shows who signed it, and saving means that you trust them.
  From GitHub the file is also held to the checksum GitHub keeps of it. What
  can be checked in neither way is refused.
- The installer runs without questions. That works for Windows Installer
  packages and for installers made with Inno Setup, NSIS or WiX; another kind
  is not started, and History says so.

## Going back to the version before

The last update of a program that winget updated from here has **Roll back**
in History. winget is asked first whether its source still has the version
that was there before; if not, nothing is touched. Then the program is
uninstalled, since most installers refuse to go back, and that version is
installed. If that fails, the newest version is put back and History says
what the installer printed. The update that was undone is skipped until a
newer one is out. What the program keeps in its own folders is its
uninstaller's business: a program that deletes its settings loses them.

Windows updates, drivers, firmware and the updates of other systems have no
Roll back here.

## Updates that belong together

On Linux some packages can only be updated together, such as a program and
its library. Choosing one of them installs the others that it needs, and
History lists each. When one of those is excluded, the update is left out, and
the reason names what it needs. Arch Linux updates everything or nothing.

## Waiting for a better moment

On Windows an installation that nobody asked for at that moment waits while a
program fills the screen (a game, a film, a presentation), while a program
records from a microphone (a call), while the computer runs on its battery,
and while its connection is metered. Settings, **Postpone while**, turns each
of them off. The page says what it is waiting for. It is tried again every
minute; a run that waits past its latest start is made up for like one that
was missed, if that is allowed. What you install yourself, or have installed
at a time you chose, does not wait.

**Wake the computer for a scheduled run** has Windows wake a sleeping
computer when a run is due and keeps it awake until the installation is done.
Windows has a power setting that allows such timers or not, and a computer
that is switched off is not started.

## Vulnerabilities attackers already use

Which vulnerabilities an update fixes is what its publisher says. When one of
them is on the list of vulnerabilities known to be exploited that CISA, the
United States' cybersecurity agency, publishes, the update is shown as
**Exploited in the wild**, counts as critical and is installed first.

The list is fetched from `www.cisa.gov`, once a day at the most and only when
an update that waits names a vulnerability at all. The numbers are compared on
the computer: nothing about it is sent. Without the internet the last list
goes on being used.

An opened update also says how likely an attack on the worst of its
vulnerabilities is in the next 30 days, by the Exploit Prediction Scoring
System (EPSS) of FIRST.org. Of updates that are equally serious the likeliest
is listed and installed first. The scores of all vulnerabilities, about
3 megabytes, are fetched from `epss.empiricalsecurity.com` in the same way:
once a day at the most, only when an update names a vulnerability, and
compared on the computer.

## What is not there yet

Matching an installed program that has no update against the published lists of
vulnerabilities. Those lists name products in a way that does not tell with
certainty which installed program is meant, and patchbreech does not guess.
