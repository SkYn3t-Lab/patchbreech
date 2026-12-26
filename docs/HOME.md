# patchbreech on your own computer

One computer, no portal, no database and no account. A service looks for
updates and installs them, and a page that only this computer can open shows
what it found and does what you ask.

```
patchbreech install home
patchbreech home open
```

The first command needs an administrator: run it with `sudo`, or on Windows
from a terminal opened as administrator. It makes a service named
`patchbreech-home`. The second one opens the page.

**On Windows** the page has a window of its own, made with the WebView2
runtime that is part of Windows, and the fox stands beside the clock of the
account that installed it from its next sign-in on, and at once when it is
signed in already. It shows whether the computer is up to date, has updates,
security updates or a critical vulnerability, needs a restart, or is being
checked or updated. A click opens the small window; a double click opens the
full one and puts the small one away to the taskbar, and the icon's menu opens
the full one too.
Where Windows cannot show the window, patchbreech says why in a message and
starts no browser; `--browser` is for whoever wants the page in one. On every
other system the page opens in the browser.

| Option of `patchbreech home open` | What it does |
|---|---|
| `--small` | Opens the small window, beside the clock. |
| `--browser` | Opens the page in the browser instead. |
| `--print` | Prints the address, which lets one browser in, once, within a minute. |

## The page

- **Updates** shows every installed application as a patch of a quilt. A
  larger patch reaches more of the computer. A patch with a symbol has an
  update: a triangle for a critical vulnerability, a diamond for a security
  update, a circle for the rest. Beside it is the list, with a tick for each
  and one button that installs them.
- **Software** lists what is installed. Each program can be automatic, manual
  or excluded.
- **Security** has the security updates that are not installed and how the
  computer's security settings were found to be.
- **History** has every installation, and for one that failed what the
  installer said.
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

The computer is scanned every six hours and whenever you ask.

## Who can change something

The service runs with full rights, because installing needs them. The page is
served on this computer's own address (127.0.0.1) and nowhere else.

The account that installed patchbreech can change things: `patchbreech home
open` reads a key that this account can read and lets its browser in, for 90
days. Another account of the same computer can open the page and look. To let
another account in instead, name it: `patchbreech install home --user NAME`.

## Settings of the service

| Option | What it does | Unless given |
|---|---|---|
| `--port` | The page's port. `patchbreech home open` takes the same option. | 8495 |
| `--state` | The folder for the key, the choices and the history. | `/var/lib/patchbreech-home`, on Windows `C:\ProgramData\patchbreech-home` |
| `--print` | For `patchbreech home open`: prints the address instead of opening it. It lets one browser in, once, within a minute. | |

`patchbreech uninstall home` takes the service out and leaves the folder.

## What is not there yet

Uninstalling a program, going back to the version before, an icon in the
notification area with notifications, waiting while a game or a call is
running, waking the computer for a run, and matching programs against the
published lists of vulnerabilities. A portal has the last one.
