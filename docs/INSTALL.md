# Installing patchbreech

patchbreech is one program. This page says how to put it on a machine so
that it starts with the machine and is started again if it stops: one
machine at a time, or a whole organization's.

Every way below ends the same: a service named `patchbreech-agent` (or
`patchbreech-gateway`, `patchbreech-portal`) that the machine's own service
manager keeps running.

## One command, on any system

```
patchbreech install agent --portal https://portal.example --enroll-file token.txt
```

What follows `install agent` is exactly what you would type after
`patchbreech agent`: `--allow-scripts`, `--allow-reboot`, `--proxy`, and so
on. The command:

1. copies the program to where programs live on that system
   (`/usr/local/bin/patchbreech`, `/usr/bin/patchbreech` on OpenWrt,
   `C:\Program Files\patchbreech\patchbreech.exe` on Windows);
2. enrolls the machine, in front of you, if it has no identity yet, so that
   a token that is refused is refused where you can see it;
3. makes the service for the machine's own manager and starts it.

| System | Service manager | Proved on |
|---|---|---|
| Linux with systemd | a unit in `/etc/systemd/system` | Ubuntu 24.04 |
| Alpine | an OpenRC script in `/etc/init.d` | Alpine 3.20 |
| FreeBSD | an rc.d script in `/usr/local/etc/rc.d` | FreeBSD 15.0 |
| Windows | a Windows service, as the system account | Windows 11 |
| OpenWrt | a procd script in `/etc/init.d` | written, not yet run on a device |

Run it as root, or on Windows from a terminal opened as administrator. Run
it again with other options and the service takes them. A machine that is
already enrolled needs no token. The gateway and the portal are installed
the same way:

```
patchbreech install gateway --listen :8481
patchbreech install portal --database-file /etc/patchbreech/database
patchbreech uninstall agent
```

`uninstall` stops and removes the service. It leaves the program and what
it kept (an agent's identity, a gateway's cache).

## Windows: an installer package

`patchbreech-agent-<version>.msi` installs without a window, which is what
Group Policy, Intune, Configuration Manager and every other deployment tool
want:

```
msiexec /i patchbreech-agent-0.56.0.msi /qn PORTAL=https://portal.example TOKENFILE=C:\path\token.txt
```

| Property | What it is |
|---|---|
| `PORTAL` | The portal's address. Needed with `TOKENFILE`. |
| `TOKENFILE` | A file that holds the one-time enrollment token. Without it nothing is enrolled, which is right for a machine that is being upgraded. |
| `AGENTARGS` | What else the agent is started with, such as `--allow-scripts --allow-reboot` or `--proxy http://gateway.example:8481`. |

The token is read from the file by the agent itself: it is on no command
line and in no log of the installer. The package installs the program,
enrolls the machine, and installs the service `patchbreech-agent`, which
runs as the system account, starts with the machine and is started again a
minute after it stops. Removing the package removes the service and the
program and leaves the machine's identity.

The package is built with `sh tools/msi.sh <folder>`, which needs `wixl`
from msitools. It is not signed yet. Proved on Windows 11 with Microsoft
Defender on: installed, enrolled a machine that had no identity, did work
for the portal, came back after being killed, stopped when told, and was
removed, with no detection.

If the folder already holds a `patchbreech.exe` that somebody put there by
hand, Windows Installer leaves that file alone and the installation fails.
Remove the file first.

## A whole site with one token

A token enrolls one machine unless you say otherwise. On the portal's
**Add a device** page, "A token for many machines" makes one that a whole
site's machines join with: you say how many machines it may enroll (up to
100,000), how long it lasts (a day, a week, a month or ninety days), which
tags every machine it enrolls is given, and what to call it. The token is
shown once. Put it in a file where your deployment tool can read it, and
install every machine with the same command:

```
patchbreech install agent --portal https://portal.example --enroll-file /path/to/token
msiexec /i patchbreech-agent-<version>.msi /qn PORTAL=https://portal.example TOKENFILE=C:\path\token.txt
```

The token stops at its number of machines or its last day, whichever comes
first. The same page lists the tokens in force, with who made each and how
many machines it has enrolled and has left, and withdraws any of them at
once. The machines a token enrolled stay enrolled when it ends or is
withdrawn. Only a hash of a token is kept, so a token that was lost cannot
be shown again: withdraw it and make another.

## What is not here yet

- The portal handing out its own program, and a one-line install that
  fetches it.
- Packages for Linux (`.deb`, `.rpm`).
- A signed Windows package.
