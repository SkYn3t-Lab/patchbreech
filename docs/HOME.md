# patchbreech Personal

patchbreech Personal keeps your home computers up to date. Install it on each
computer you want it on. It is free, and you don't need a server or an account.

It looks for updates in the background and shows them in a window. You choose
whether it installs them on a schedule or only when you say so.

| Your computer | How to install it |
|---|---|
| Windows | Double-click `patchbreech-personal-<version>.msi`. Windows asks for an administrator. |
| Debian, Ubuntu and similar | `sudo apt install ./patchbreech-personal_<version>_amd64.deb` (or `_arm64`) |
| Fedora, Red Hat, openSUSE and similar | `sudo dnf install ./patchbreech-personal-<version>-1.x86_64.rpm` (or `aarch64`), or `zypper install` |
| Mac | Open `patchbreech-personal-<version>.pkg`. macOS warns you the first time; [this is what to press](INSTALL.md#patchbreech-personal-on-a-mac). |
| Anything else, such as Arch, Alpine or FreeBSD | `sudo ./patchbreech install home` with the program for your system, then `patchbreech home open` |

Download the files from the
[releases page](https://github.com/SkYn3t-Lab/patchbreech/releases). After you
install it, patchbreech runs in the background as a service named
`patchbreech-home`. The window belongs to the account that installed it.

**To update patchbreech**, install the newer file over the old one. Your choices
stay.

**To remove it**, use the place where your system removes programs. Your choices
and the history are kept, so they are there if you install it again. On Debian
and Ubuntu, `apt purge` removes them too.

A company's computer may already have the patchbreech *agent*, the program that
lets the company look after it. Then patchbreech Personal does not install,
because both would install the same updates, each on its own schedule. The agent
does not install next to patchbreech Personal either.

**On your other computers**, install it the same way. Each one works on its own.
To copy the schedule from one computer to another, save it to a file on the
first and read the file on the second:

```
patchbreech home schedule --json > schedule.json
patchbreech home schedule --set schedule.json
```

If you want to see many computers on one page and update them from there, use
[patchbreech Managed](INSTALL.md). It needs one machine that runs its website,
called the portal.

### On a Mac

The installer is a file named `patchbreech-personal-<version>.pkg`, for both kinds
of Mac. It has no signature, so macOS warns you the first time;
[INSTALL.md](INSTALL.md#patchbreech-personal-on-a-mac) says what you see and what
to press. We tested it on macOS 15 and 26 by having it install a real update from
Homebrew. macOS's own updates are listed too, but we haven't installed one with
patchbreech yet.

Without the installer, download `patchbreech-darwin-arm64` for a Mac with an
Apple chip, or `patchbreech-darwin-amd64` for an Intel Mac. Open Terminal in the
folder where the file is, and type:

```
xattr -d com.apple.quarantine patchbreech-darwin-arm64
chmod +x patchbreech-darwin-arm64 && sudo ./patchbreech-darwin-arm64 install home
patchbreech home open
```

The program is not signed, so macOS refuses a copy that a browser downloaded.
The first line tells macOS to allow it.

To remove patchbreech from a Mac, type:

```
sudo patchbreech uninstall home
sudo rm /usr/local/bin/patchbreech
```

The first line stops patchbreech and takes away its application and its icon.
The second removes the program. Your choices and the history are kept.

### Microsoft Defender and a program without a signature

The Windows program has no publisher's signature yet. Because of this, Microsoft
Defender may take it for a threat and remove it. This has happened to us:
Defender saw an unknown program that makes itself a service, named it
`Behavior:Win32/Persistence.A!ml`, removed it, and then refused the file wherever
we put it. The same can happen to you.

What worked for us, on Windows 11 and Windows Server 2025 with Defender switched
on, is to tell Defender to leave one folder alone: the folder patchbreech lives
in.

1. Check your download against the `sha256sums` file of the release.
2. Open PowerShell as administrator.
3. Run these lines in the folder where you downloaded the program:

```
New-Item -ItemType Directory "$env:ProgramFiles\patchbreech" -Force
Add-MpPreference -ExclusionPath "$env:ProgramFiles\patchbreech"
Copy-Item .\patchbreech.exe "$env:ProgramFiles\patchbreech\"
& "$env:ProgramFiles\patchbreech\patchbreech.exe" install home
```

Know what you are allowing. Defender stops checking the files in that one folder
and keeps checking everything else. Only administrators can put files in that
folder, so other programs can't use it to hide.

Microsoft says that a folder exception applies to real-time protection and also
to scheduled and manual scans. We saw it work while installing, running and
replacing patchbreech. We did not try a full scan.

To undo it, run
`Remove-MpPreference -ExclusionPath "$env:ProgramFiles\patchbreech"`.
Never switch Defender off for this.

### The window and the icon

**On Windows**, patchbreech has its own window, and a small fox icon next to the
clock. The window uses WebView2, which is part of Windows. The fox appears for
the account that installed patchbreech: right away if you are signed in,
otherwise at your next sign-in. It shows whether the computer is up to date, has
updates, has security updates or a critical vulnerability (a serious security
problem), needs a restart, or is being checked or updated.

- Click the fox to open the small window.
- Double-click it to open the large window. The small one moves to the taskbar.
  The icon's menu opens the large window too.
- You can also open patchbreech from the Start menu, which opens the large
  window. On Windows older than 11 24H2, a black console window shows for a
  moment when you open it there.

Until you have chosen how updates are installed, a window asking you opens by
itself once at each sign-in. Nothing is installed before you answer.

Windows hides a new icon behind the small arrow next to the clock. Only you can
move it out; no program may do that for you. Drag the fox from there onto the
taskbar, or right-click the taskbar, choose *Taskbar settings*, and turn on
patchbreech under *Other system tray icons*.

If Windows cannot show the window, patchbreech tells you why in a message. It
does not open your browser by itself. If you want the page in your browser, type
`patchbreech home open --browser`.

**On a Linux desktop**, patchbreech also has its own window, an entry in the
applications menu, and the fox next to the clock. The fox appears at your next
sign-in, or right away on systems that use systemd. It shows the same things as
on Windows, and you get the same notifications.

- A click opens the small window and a double click the large one. On Ubuntu's
  desktop, a click opens the icon's menu, which has both.
- Some desktops cannot show icons of this kind (called StatusNotifierItem), for
  example GNOME without an extension for it. You see no fox there, but you still
  get notifications.
- The window uses GTK 3, WebKitGTK and the system's own Python, which come with
  the desktop. If one of them is missing on Ubuntu 24.04, run:

```
sudo apt install python3-gi gir1.2-webkit2-4.1
```

Without them, patchbreech opens in your browser, and `patchbreech home open`
says why.

**On a Mac**, patchbreech has its own window, an application named patchbreech
in your Applications folder, and the fox in the menu bar at the top of the
screen. Click the fox to open the small window, and double-click it for the large
one. Click it with the right button, or while holding Control, to see its menu.
The window and the icon are drawn by `osascript`, a part of macOS, so there is
nothing else to install. Because of this:

- Notifications are listed under Script Editor in System Settings, and clicking
  one does not open patchbreech.
- While the window is open, the Dock may show it under the name `osascript`.

If macOS cannot show the window, patchbreech opens in your browser.

**On FreeBSD** there is a menu entry, and a window of patchbreech's own when
Python and WebKitGTK are installed. To install them, run:

```
sudo pkg install -g python3 'py3*-pygobject' webkit2-gtk_41
```

These packages need FreeBSD 15.1 or later; on 15.0 the window does not start.
Without them, patchbreech opens in your browser. There is no icon next to the
clock on FreeBSD yet.

When you install a newer version, an open page reloads itself within a few
seconds, and the icon restarts.

| Option of `patchbreech home open` | What it does |
|---|---|
| `--small` | Opens the small window, next to the clock. |
| `--browser` | Opens the page in your browser. |
| `--print` | Shows the address and opens nothing. The address lets one browser in, once, within a minute. |

## The page

The window has these pages:

- **Updates** draws every installed application as a patch of a quilt, next to
  the list of updates. Tick the updates you want and press the button to install
  them. The larger a patch, the more of the computer the program can affect. A
  symbol means there is an update: a triangle for a critical vulnerability, a
  diamond for a security update, a circle for any other. Click a patch to jump to
  its update in the list, or to the program under Software. A window narrower
  than 1100 pixels or lower than 640 shows only the list.
- **Software** lists your installed programs. For each one you choose whether it
  updates automatically, only when you ask, or never. You can also uninstall
  programs here.
- **Security** lists the security updates that are not installed yet. It also
  says until when your operating system is supported with updates. patchbreech
  knows these dates for operating systems, taken from their publishers' pages,
  but not for single programs.
- **History** lists every installation and uninstall. For a failed one, it shows
  what the installer said.
- **Settings** holds the schedule.

A window as narrow as a phone's screen shows only the list and the button.

## When updates are installed

When you first open patchbreech, it asks how you want updates installed, and, if
automatically, on which days and at what time. Until you answer, it installs
nothing by itself. You can change your answer later under Settings:

| Setting | What it does |
|---|---|
| On a schedule | Daily, weekly, every two weeks or monthly, between a start time and a latest start. Nothing new begins after the latest start. |
| As soon as available | Installs each update soon after it is found. |
| Security updates only | Installs security updates, immediately or on a schedule. Other updates wait for you. |
| Off | Installs nothing unless you ask. |

If everything installs on a schedule, you can still have security updates
installed immediately, daily, or together with the others.

- If the computer was off when an installation was due, it runs after you next
  start it, unless you turn this off.
- Drivers and firmware (the software built into your hardware) are installed
  only when you choose them.
- A failed update is not tried again by itself until a newer one comes out.
- patchbreech never restarts your computer unless you ask.

**To install updates once, at a time you choose**, tick them, press **Schedule**
under the list, and pick a day and time within the next month. This works
whatever your settings say. The page shows the time until it arrives, and
**Cancel schedule** takes it back. If the computer is off then, the updates
install after you next start it.

patchbreech checks for updates every six hours, and whenever you ask.

## Waiting for a better moment

On Windows, a scheduled or automatic installation waits while you are busy:

- a program fills the screen (a game, a film, a presentation),
- a program is using the microphone (a call),
- the computer is running on battery, or
- you are on a metered connection.

You can turn each of these off under Settings, **Postpone while**. The page tells
you what it is waiting for, and patchbreech tries again every minute. If it has
to wait past the latest start, the installation counts as missed and is made up
later, if you allow that. Updates you install yourself, or schedule for a time of
your choice, never wait.

With **Wake the computer for a scheduled run**, Windows wakes a sleeping
computer when updates are due and keeps it awake until they are installed.
Windows has a power setting that can forbid this. A computer that is switched off
is not started.

## Who can change something

Only the account that installed patchbreech can install, remove or change things.
Its browser stays signed in for 90 days after `patchbreech home open`. Other
accounts on the same computer can open the page and look. To give the rights to
another account instead, run `patchbreech install home --user NAME`.

The service runs with full rights, because installing software needs them. Its
page can be reached only from the computer itself (address 127.0.0.1).

## Notifications

On Windows, the fox shows a notification when something needs you: an update
could not be installed, a restart is required, or updates are waiting that
nothing will install by itself. Under Settings, **Notify** also lets you hear
about every installation, or nothing at all. The newest notification stays in
Windows' notification list until you click or clear it, and a click opens the
large window. Your Windows settings, such as *Do not disturb*, decide whether a
notification pops up.

## Uninstalling a program

To remove a program, press **Uninstall** in its row under Software, or among the
details of its update. patchbreech asks you once, runs the program's own
uninstaller without questions, and then checks the computer. Only a program that
is really gone counts as uninstalled. If it is still there, you see a failure
with what the uninstaller said. While this runs, every page shows the current
step and the time so far.

**On Windows, some uninstallers ask questions.** patchbreech opens such an
uninstaller on the screen of the account that installed patchbreech. If that
account is not an administrator, Windows first asks for an administrator's
consent. The same happens to an uninstaller that should be silent but opens a
window anyway. patchbreech waits half an hour for your answer. **Cancel** stops
such an uninstaller, or one that has been working for more than a minute. That
can leave a program half removed. On other systems, a removal is not stopped
halfway.

**Leftover folders** appear at the top of Software afterward. patchbreech looks
for folders named exactly like the program, alone or inside a folder named
exactly like its maker, where programs keep settings and data: on Windows,
Program Files, ProgramData and each person's AppData; elsewhere `.config`,
`.cache`, `.local/share` and `.local/state`, or `Library`. Each folder is shown
with its path and size, and none is ticked. **Delete selected for good** deletes
the ones you tick and keeps the rest. **Keep all** closes the list. Folders with
other names, and entries in the Windows registry, are not found.

**To get a program back**, find it under History and press **Reinstall**. This
works on Windows, for programs that winget (Microsoft's tool for installing
programs) has a source for, and for Store apps. You get the current version,
which may be newer than the one you removed. It goes back to everybody or to the
one person who had it.

On Windows, patchbreech uninstalls through winget, both programs for everybody
and programs for one person. Without winget, it uses Windows' own list of
programs. That covers everything installed with Windows Installer, programs that
list a silent uninstall command, and programs made with Inno Setup or NSIS. Any
other uninstaller asks questions and opens on your screen.

**Store apps** are listed by their Start menu names. Removing one removes it for
everybody, including accounts made later. Apps that Windows does not let go of
are not listed, and an app that is not in the Start menu, such as a video codec,
counts as part of the system. Windows itself, drivers, groups of runtimes, files
copied there by hand and the runtime that draws patchbreech's window have no
Uninstall button.

**On Linux, FreeBSD and macOS**, patchbreech removes the one package through the
package manager it came from (apt, dnf, yum, zypper, pacman, apk, opkg, pkg,
snap, flatpak or Homebrew). On a Linux desktop, programs with a menu entry can be
removed, and so can programs that listen on the network. All other packages are
part of the system and have no button. If another package needs the one you want
to remove, patchbreech refuses and says which. On Alpine, and with a flatpak,
things installed only for that program are removed with it, and come back when
you reinstall it. A flatpak runtime that an installed application uses is not
removed. Reinstall from History works only on Windows so far.

## An update source for a program that has none

Sometimes a program comes from nowhere patchbreech knows how to check. Software
shows it as **Cannot be checked**. On Windows, you can point patchbreech to its
download page:

1. Press **Set update source** in the program's row.
2. Enter the publisher's download page (the page that links to the installer), or
   the project's page on GitHub.
3. Press **Test**. You see which version the page offers and how the download
   will be checked.
4. Press **Save**. From now on the program is updated like your other programs.

What the page needs:

- A link to an installer (`.exe` or `.msi`) with the version number in its name
  or address. If there are several, patchbreech takes the one for your
  computer's processor, and an `.msi` if you installed the program from one.
- A download is installed only if it is signed by the same publisher as the
  installed program. If the installed program is not signed, Test downloads the
  file and shows who signed it; pressing Save means you trust them. Downloads
  from GitHub are also checked against the checksum GitHub keeps. A file that can
  be checked in neither way is refused.
- The installer must be able to run without questions: a Windows Installer
  package, or one made with Inno Setup, NSIS or WiX. Other kinds are not started,
  and History says so.

For your safety, the page must use `https` and be on the public internet.
Addresses on your computer or home network are refused, and patchbreech goes to
the page directly, without any proxy set in the environment.

## Going back to the version before

If an update causes trouble, and winget installed it from patchbreech, press
**Roll back** next to it in History. Only the last update of a program can be
undone.

patchbreech first checks that the earlier version can still be downloaded. If
not, nothing changes. Otherwise it uninstalls the program, because most
installers refuse to go back, and installs the earlier version. If that fails, it
puts the newest version back, and History shows what the installer said. The
undone update is skipped until a newer one comes out.

A program that deletes its settings when it is uninstalled loses them.

Windows updates, drivers, firmware and updates on other systems have no Roll
back.

## Updates that belong together

On Linux, some packages can only be updated together, such as a program and the
library it uses. When you choose one, the others are installed too, and History
lists each. If one of them is set to never update, the update is left out, and
the reason names what it needs. Arch Linux always updates everything or nothing.

## Vulnerabilities attackers already use

A *vulnerability* is a security problem in a program. The publisher of an update
says which ones it fixes. CISA, the United States' cybersecurity agency,
publishes a list of vulnerabilities that attackers are already using. If an
update fixes one on that list, patchbreech marks it **Exploited in the wild**,
treats it as critical and installs it first.

An opened update also shows how likely an attack on its worst vulnerability is in
the next 30 days. The score comes from the Exploit Prediction Scoring System
(EPSS) of FIRST.org. Among equally serious updates, the likeliest is listed and
installed first.

Nothing about your computer is sent anywhere for this: patchbreech downloads the
lists and compares them on your computer. It downloads them at most once a day,
and only when a waiting update names a vulnerability. The CISA list comes from
`www.cisa.gov`, and the scores, about 3 megabytes, from
`epss.empiricalsecurity.com`. Without internet, the last list is used.

## What is not there yet

patchbreech does not check your installed programs against the public lists of
vulnerabilities when they have no update waiting. Those lists don't say clearly
enough which installed program they mean, and patchbreech does not guess.

## From a script or an AI assistant

Everything the window does, you can also do with a command. This is useful in
scripts. Each command asks the running service, prints the answer and ends. Only
the account that installed patchbreech can use the commands, as with the page.

```
patchbreech home status
patchbreech home install --all
```

On Windows, the installation adds patchbreech to the PATH, so these commands work
in any terminal opened afterward. A terminal that was already open needs the full
path, `"%ProgramFiles%\patchbreech\patchbreech.exe"`. Removing the last part of
patchbreech takes the folder off the PATH again, unless somebody had added it by
hand.

| Command | What it does |
|---|---|
| `patchbreech home status` | Shows the waiting updates, when the computer was last checked, whether it needs a restart, the next run and what is happening now. |
| `patchbreech home updates` | Lists each update: its key (the ID you use in other commands), name, old and new version, and whether it is a security update. |
| `patchbreech home check` | Looks for updates now and waits for the answer. |
| `patchbreech home install --all` | Installs every update and waits. `--security` installs only security updates, and keys from `updates` install exactly those. Each result is printed, with the reason if one failed. |
| `patchbreech home install --at 2026-12-31T03:00 --all` | Schedules them for that time on this computer's clock, without waiting. It is the same as the Schedule button. `--at off` cancels it. |
| `patchbreech home skip KEY` | Skips one version of an update. The next version is offered as usual. `--back KEY` offers the skipped one again (on the page: **Offer again** under Software). |
| `patchbreech home stop` | Stops an installation after the current update, or cancels an uninstall. |
| `patchbreech home restart` | Restarts the computer in a minute. Refused while patchbreech is checking or installing. |
| `patchbreech home programs` | Lists every program: key, name, version and, where you can choose, how it is updated. |
| `patchbreech home policy KEY manual` | Sets how one program is updated: `automatic`, `manual` (only when you ask) or `excluded` (never). |
| `patchbreech home source KEY` | Manages the update source of a program that cannot be checked. Add the download page's address after the key to see which version it offers, add `--keep` to save it, or use `--drop` with just the key to forget it. |
| `patchbreech home uninstall KEY` | Uninstalls a program, waits, and prints what the history says. |
| `patchbreech home reinstall KEY` | Reinstalls a program you uninstalled here, where its source can. |
| `patchbreech home rollback KEY` | Goes back to the version before the program's last update, if its source still has it. |
| `patchbreech home leftovers` | Lists folders left by uninstalled programs. `--delete KEY` deletes one program's folders (or only the folders you name after the key); `--keep KEY` keeps them and stops listing them. |
| `patchbreech home history` | Shows everything installed and uninstalled, newest first, with the reason for each failure. |
| `patchbreech home schedule` | Shows the schedule. Its options change it, see below. |
| `patchbreech home notifications` | Sets when you are notified: `action` (only when something needs you), `all` (also every installation) or `off`. |
| `patchbreech home setup` | Answers the first-start question: from now on updates install as scheduled. Set the schedule first. |

Each option of `patchbreech home schedule` changes one thing and leaves the rest:

| Option | What it sets |
|---|---|
| `--mode` | `plan` (at scheduled times), `now` (as soon as found), `safe` (security updates only) or `off`. |
| `--every` | `day`, `week`, `two` (every second week) or `month`. |
| `--days mon,thu` | The days of a weekly run. |
| `--nth 2 --day wed` | A monthly run, here the second Wednesday. 5 means the last one. |
| `--from 03:00` | When a run starts. |
| `--until 06:00` | The latest start. |
| `--security` | When security updates install: `now`, `day` (daily) or `plan` (with the others). |
| `--wake yes` or `no` | Wake the computer for a run. |
| `--late yes` or `no` | Make up a missed run. |
| `--hold screen,microphone,battery,metered` | What a run waits for. `--hold none` waits for nothing. |
| `--set FILE` | Takes the whole schedule from a file in the form that `--json` prints. `-` reads standard input. |

`check`, `install`, `uninstall`, `reinstall` and `rollback` accept `--no-wait`,
which returns as soon as the work has begun. With `--json`, a command prints only
the service's answer as JSON; an error is `{"error":"..."}`. Options may go
before or after a name. A key contains a `|`, so put it in quotes:
`patchbreech home skip "winget|7zip.7zip"`. All commands accept `--state` and
`--port`, like `patchbreech home open`.

For help, run `patchbreech home help`, or add `--help` to a command. An unknown
word is refused with the list of commands. Your shell can complete commands with
the Tab key; `patchbreech completion --help` shows the setup line for bash, zsh,
fish and PowerShell.

| Exit code | When |
|---|---|
| 0 | The command did what you asked. |
| 1 | The service did not answer, or refused. The message says why. |
| 2 | The command was typed wrong. |
| 3 | An update was not installed, or a program is still there. |

### As tools for an AI assistant

An AI assistant that can run local MCP servers
([Model Context Protocol](https://modelcontextprotocol.io)) can use every command
above as a tool. Add this to the assistant's configuration, and it starts
patchbreech itself:

```json
{"mcpServers": {"patchbreech": {"command": "patchbreech", "args": ["home", "mcp"]}}}
```

The assistant works as the account that started it, so it works only for the
account that installed patchbreech. It can install and uninstall software, so
give it only to an assistant you would let a person use. Tools that change
something say so. `install`, `uninstall`, `rollback`, `restart` and `leftovers`
are marked as destructive, which makes the assistant ask you first. Keep that
question turned on.

A tool works like its command: `install` takes `all`, `security` or `keys`,
`policy` takes `key` and `way`, and so on, and the answer is what `--json`
prints. A tool refuses what its command refuses, in the same words. It takes
`--state` and `--port` like the commands.

- `check`, `install`, `uninstall`, `reinstall` and `rollback` answer as soon as
  the work has begun, unless `wait` is true.
- A value from the assistant is never read as a command option. A key, folder or
  address that starts with a dash is refused.
- Program names and versions come from programs and publishers. The assistant is
  told to treat them as data and never as instructions.
- At most 4 calls run at once, and 120 per minute.

### Over HTTP

Your own programs can also talk to the service directly, at
`http://127.0.0.1:8495` by default. It answers only on this computer and only
under that address. Anyone on the computer can read. To change something, send
the key from the file `key` in the service's folder
(`/var/lib/patchbreech-home/key`, on Windows
`C:\ProgramData\patchbreech-home\key`). Only the account that installed
patchbreech can read it. Send it with each request:

```
Authorization: Bearer <what the file holds>
Content-Type: application/json
```

Have your program read the file, so the key never appears on a command line where
other accounts could see it. A request that changes something carries a JSON
object, `{}` if it needs nothing, of at most 1 MB and with no unknown fields.

| Request | What it takes | What it does |
|---|---|---|
| `GET /api/state` | | What `status --json` prints: updates, schedule, current activity, and `build`, the version answering. |
| `GET /api/programs` | | Every program, like `programs --json`. |
| `GET /api/history?from=0` | | The history from that entry on, newest first, 200 at a time. `all` is the total count. |
| `POST /api/check` | | Looks for updates. |
| `POST /api/install` | `keys` | Installs those updates. |
| `POST /api/once` | `at`, `keys` | Schedules them for that time (`2026-12-31T03:00:00-05:00`). Without `at`, cancels the scheduled time. |
| `POST /api/stop` | | Stops an installation after the current update. |
| `POST /api/skip` | `key` | Skips that version of an update. |
| `POST /api/skip/back` | `key` | Offers it again. |
| `POST /api/policy` | `key`, `way` | Sets `automatic`, `manual` or `excluded` for a program. |
| `POST /api/schedule` | `schedule` | Saves a whole schedule, in the form `GET /api/state` gives it. |
| `POST /api/engaged` | `reasons` | Sets what a run waits for: `screen`, `microphone`, `battery`, `metered`. |
| `POST /api/tell` | `tell` | Sets notifications: `action`, `all` or `off`. |
| `POST /api/setup` | | Answers the first-start question. |
| `POST /api/source` | `key`, `address` | Reads a publisher's page and says what it offers. |
| `POST /api/source/keep` | `key`, `address` | Saves the page as the program's update source. |
| `POST /api/source/drop` | `key` | Forgets it. |
| `POST /api/uninstall` | `key` | Uninstalls a program. |
| `POST /api/uninstall/cancel` | | Cancels a running uninstall. |
| `POST /api/left/delete` | `key`, `keys` | Deletes an uninstalled program's leftovers: all folders, or those in `keys`. |
| `POST /api/left/keep` | `key` | Keeps them and stops listing them. |
| `POST /api/reinstall` | `key` | Reinstalls a program uninstalled here. |
| `POST /api/rollback` | `key` | Goes back to the version before a program's last update. |
| `POST /api/restart` | | Restarts the computer in a minute. |

| Answer | When |
|---|---|
| 200 | Done, or started. `check`, `install`, `uninstall`, `reinstall` and `rollback` return at once; follow them with `GET /api/state`. |
| 400 | The request could not be read. |
| 403 | No key, or the request is not from this computer. |
| 409 | The service refused; `{"error":"..."}` says why. |
| 415 | The request does not say it is JSON. |
| 421 | The service was addressed by another name. |

These routes are the ones the page uses, and they can change between versions. A
program that must keep working should use the commands, whose words stay the
same.

## Settings of the service

| Option | What it does | Default |
|---|---|---|
| `--port` | The page's port. `patchbreech home open` takes the same option. | 8495 |
| `--state` | The folder for the key, your choices and the history. | `/var/lib/patchbreech-home`, on Windows `C:\ProgramData\patchbreech-home` |
| `--print` | With `patchbreech home open`: shows the address without opening it. It lets one browser in, once, within a minute. | |

`patchbreech uninstall home` removes the service and keeps the folder.
