# Installing patchbreech Managed

This page is for companies and IT teams. If you only want to keep your own
computers at home up to date, install [patchbreech Personal](HOME.md) instead. Use
only one of the two on a computer.

patchbreech Managed has two parts you install:

- **the portal**, the website that shows all of your machines, on one server;
- **the agent**, a small program that finds and installs updates, on every machine.

A third part, **the gateway**, is only needed for machines without internet access.
The commands below install a part so that it starts together with the machine.

It is free for up to 25 machines. If your organization has more, it needs a license:
write to [patchbreech@skyn3tlab.com](mailto:patchbreech@skyn3tlab.com).

However you install it, the result is a service named `patchbreech-agent` (or
`patchbreech-gateway`, `patchbreech-portal`) that the machine starts and keeps
running. On FreeBSD the agent's service is called `patchbreech_agent`, and on
macOS `com.patchbreech.agent`.

## One command, on any system

To put an agent on one machine, save the enrollment token (the code from the
portal's **Add a device** page that lets a machine join) in a file, and run:

```
patchbreech install agent --portal https://portal.example --enroll-file token.txt
```

Run it as root, or on Windows from a terminal opened as administrator. The
command:

1. copies the program to where programs live on that system
   (`/usr/local/bin/patchbreech`, `/usr/bin/patchbreech` on OpenWrt,
   `C:\Program Files\patchbreech\patchbreech.exe` on Windows);
2. enrolls the machine while you watch, if it has not joined yet, so you see it
   at once if the token is refused;
3. creates the service and starts it.

After that the machine shows up in the portal.

You can add any option of `patchbreech agent` after `install agent`, such as
`--allow-scripts`, `--allow-reboot` or `--proxy`. To change the options later, run
the command again. A machine that already joined needs no token.

The gateway and the portal are installed the same way:

```
patchbreech install gateway --listen :8481
patchbreech install portal --database-file /etc/patchbreech/database
patchbreech uninstall agent
```

`uninstall` stops and removes the service. It leaves the program and its data (an
agent's identity, a gateway's downloads).

It has been tested on these systems:

| System | How the service is made | Proved on |
|---|---|---|
| Linux with systemd | a unit in `/etc/systemd/system` | Ubuntu 24.04 |
| Alpine | an OpenRC script in `/etc/init.d` | Alpine 3.20 |
| FreeBSD | an rc.d script in `/usr/local/etc/rc.d` | FreeBSD 15.0 |
| Windows | a Windows service, as the system account | Windows 11 |
| OpenWrt | a procd script in `/etc/init.d` | OpenWrt 24.10, on an emulated router |

### On OpenWrt

The agent's identity is in `/etc/patchbreech`, because OpenWrt keeps `/var` only
in memory. The log stays in memory, in `/var/log/patchbreech`, to spare the flash
storage. The program takes about 18 MB of the device's storage.

Upgrading OpenWrt to a new release erases everything except settings. The
service, the identity and the files named by `--ca`, `--state` and `--targets`
are kept (a list in `/lib/upgrade/keep.d` says so). The program is not kept,
because on some devices a program in the kept settings could cut them short. Once
the device is back, the service downloads the program again from the portal and
checks it. This needs a portal that hands out programs (`--programs`, see
docs/PORTAL.md). Without one, copy the program back to `/usr/bin/patchbreech` by
hand. Until then the service tries every minute and notes it in the system log.

## The portal in Docker

`tools/docker/compose.yaml` starts a portal together with its database, using the
newest release. These commands make two files with a random database password,
which you never have to know:

```sh
mkdir -m 700 -p patchbreech/secrets && cd patchbreech
curl -fsSLO https://raw.githubusercontent.com/SkYn3t-Lab/patchbreech/main/tools/docker/compose.yaml
p=$(openssl rand -hex 24)
printf '%s' "$p" >secrets/password
printf 'postgres://patchbreech:%s@database:5432/patchbreech?sslmode=disable' "$p" >secrets/database
chmod 644 secrets/password secrets/database
docker compose up -d
docker compose cp portal:/data/admin-token admin-token
```

Open `http://127.0.0.1:8480` on that machine and sign in with what is in
`admin-token`. Agents on other machines need HTTPS: put your reverse proxy in
front, as docs/PORTAL.md describes. The two files in `secrets` can be read by
anybody who can get into that folder, so keep the folder open to you alone.

**To move to a new release**, back the portal up first: a newer version may change
the database, and you cannot undo that.

```sh
docker compose exec portal /patchbreech portal backup --database-file /run/secrets/database /data/before-update
docker compose cp portal:/data/before-update .
docker compose pull && docker compose up -d
```

## Windows: an installer package

For Group Policy, Intune, Configuration Manager and other deployment tools, use
`patchbreech-agent-<version>.msi`. It installs without a window:

```
msiexec /i patchbreech-agent-<version>.msi /qn PORTAL=https://portal.example TOKENFILE=C:\path\token.txt
```

| Property | What it is |
|---|---|
| `PORTAL` | The portal's address. Needed with `TOKENFILE`. |
| `TOKENFILE` | A file with the enrollment token. Without it the machine is not enrolled, which is right when you only upgrade it. |
| `AGENTARGS` | Other options for the agent, such as `--allow-scripts --allow-reboot` or `--proxy http://gateway.example:8481`. |

The agent reads the token from the file, so the token appears on no command line
and in no installer log. The package installs the program, enrolls the machine
and installs the service `patchbreech-agent`. The service runs as the system
account, starts with the machine and restarts a minute after it stops. Removing
the package removes the service and the program and keeps the machine's identity.

The package is not signed yet. It has been tested on Windows 11 with Microsoft
Defender on: it installed, enrolled a new machine, did work for the portal, came
back after being killed, stopped when told and was removed, and Defender reported
nothing.

If the folder already has a `patchbreech.exe` that somebody copied there by hand,
the installation fails. Delete that file first.

**Some older packages cannot be removed or upgraded.** Versions 26.12.9 to
26.12.13, 26.12.15, 26.12.17, 26.12.18, 26.12.20 to 26.12.23, 26.12.28, 26.12.29
and 26.12.31 install and work, but Windows shows error 2731 when you remove one
or install a newer one over it. Run
[`repair-installed.ps1`](../tools/windows/repair-installed.ps1) once as
administrator. It fixes Windows' stored copy of the installer and changes nothing
else:

```
powershell -ExecutionPolicy Bypass -File repair-installed.ps1
```

To build the package yourself, run `sh tools/msi.sh <folder>`. It needs `wixl`
from msitools.

## Linux: a .deb or an .rpm

For Ansible, Puppet and other ways of managing Linux machines, use
`patchbreech_<version>_amd64.deb` or `patchbreech-<version>-1.x86_64.rpm` (there
are arm64 files too):

```
apt install ./patchbreech_<version>_amd64.deb
dnf install ./patchbreech-<version>-1.x86_64.rpm
```

A package contains the program (`/usr/bin/patchbreech`), the systemd service
`patchbreech-agent` and an example settings file. Your settings go in
`/etc/patchbreech/agent.env`, which only root can read:

```
PATCHBREECH_PORTAL=https://portal.example
PATCHBREECH_ENROLL_FILE=/etc/patchbreech/token
```

Put a token from the portal's **Add a device** page in `/etc/patchbreech/token`.
The settings file also has commented-out lines for the other settings (scripts,
restarts, a certificate authority, a gateway).

You can do this in either order:

- **Settings first, then the package.** Your tool writes the two files and
  installs the package. The agent starts and enrolls the machine; nothing else is
  needed.
- **Package first.** With no settings, the package writes the example, starts
  nothing and tells you what to do. Fill in the portal address, add the token and
  run `systemctl enable --now patchbreech-agent`.

The token is read once, when the machine is enrolled; you can delete the file
afterward.

**Upgrading** replaces the program and restarts a running agent. A stopped agent
stays stopped, and your settings are never overwritten. **Removing** the package
stops the agent and keeps the settings and identity, so reinstalling brings back
the same device. `apt purge` removes them too.

If the machine already has an agent made by `patchbreech install agent`, that one
keeps running and the package tells you so. To use the package's agent, run
`patchbreech uninstall agent`.

The packages have been tested on Ubuntu 24.04 (the `.deb`) and Rocky Linux 9.4
(the `.rpm`), both on amd64: installed with no settings, enrolled with a portal
named, replaced by a newer package, removed, installed again over the settings,
and removed completely. The arm64 packages are built the same way but have not
been installed anywhere.

**To build and sign packages yourself**, run `sh tools/packages.sh <folder>`,
which needs `dpkg-deb` for `.deb` and `rpmbuild` for `.rpm`. To sign each `.rpm`
with your GnuPG key, add the key's ID after the version:
`sh tools/packages.sh <folder> "" <signing key>`. This uses `rpmsign` (package
`rpm-sign` on dnf systems). To sign a package that is already built, run
`sh tools/linux/sign-rpm.sh <signing key> <package>`. `.deb` files are not signed
individually: apt trusts them through the signed index of their repository (next
section).

Signing with `tools/linux/sign-rpm.sh` has been tested on Rocky Linux 9 with rpm
4.16. Signing while building has been tested on Ubuntu 24.04 with rpm 4.18: with a
key, it built packages for both processors, and rpm with only that key found each
`.rpm` signed with it; without a key, nothing was signed. If a package cannot be
signed, the script removes it from the folder and tells you what was and was not
built; this has not happened on any machine yet.

## Linux: a repository of your own

With your own package repository, `apt install patchbreech` and
`dnf install patchbreech` work, and upgrades arrive with your other updates. You
need a web server that serves files. Run:

```
sh tools/repository.sh <folder of packages> <folder to make the repository in> [signing key]
```

This makes `apt/` (for Debian and Ubuntu: packages in `pool/`, index and checksums
in `dists/stable/`) and `rpm/` (for dnf and yum: packages and `repodata/`) in the
second folder. It needs `apt-ftparchive` (package `apt-utils`) for apt and
`createrepo_c` for dnf, and makes whichever it has the tool or the packages for.
To publish a new version, add its packages to the first folder and run the
command again.

At the end the script prints what each machine needs, using the address in the
environment variable `REPOSITORY_URL`. For apt, the file
`/etc/apt/sources.list.d/patchbreech.sources`:

```
Types: deb
URIs: https://packages.example/apt
Suites: stable
Components: main
Signed-By: /etc/apt/keyrings/patchbreech.asc
```

For dnf, `/etc/yum.repos.d/patchbreech.repo`:

```
[patchbreech]
name=patchbreech
baseurl=https://packages.example/rpm
enabled=1
gpgcheck=0
repo_gpgcheck=1
gpgkey=https://packages.example/rpm/patchbreech.asc
```

**Sign the repository** by giving your GnuPG key ID as the third argument. The
script signs with a key you already have, and stops if it finds none (in your
usual GnuPG folder, or the folder in `GNUPGHOME`). It signs the apt index both
ways apt reads it (`InRelease`, and `Release.gpg` next to `Release`) and the dnf
index (`repodata/repomd.xml.asc`), and puts the public key in each repository as
`patchbreech.asc`. On apt machines, save the key as the file named in `Signed-By`
(create `/etc/apt/keyrings` if it is missing). dnf downloads it from `gpgkey` when
it first needs it.

**Without a key**, the script says so and prints lines that let machines accept an
unsigned repository: `Trusted: yes` instead of `Signed-By` for apt (apt refuses
an unsigned repository without it), and `repo_gpgcheck=0` without `gpgkey` for
dnf. Do this only if you trust the path to your web server.

The signed index contains the checksum of every package, which is all apt uses.
dnf can also check a signature on each `.rpm`; `tools/packages.sh` adds one when
you give it the key. The repository script checks that every `.rpm` is signed with
the same key as the index, and only then prints `gpgcheck=1`. If any package is
unsigned or was changed, it prints `gpgcheck=0` and says why. A system that
insists on signed packages will then refuse them.

What has been tested, with `tests/repository.sh`:

- Unsigned repository, on Ubuntu 24.04 with apt and Rocky Linux 9 with dnf: the
  package installed by name, and the normal upgrade moved to a newer version once
  published. apt refused the repository until told to trust it.
- Signed repository, same two systems, with a throwaway key kept apart from the
  account's own: apt and dnf refused an index changed after signing, and then
  installed the package by name with no trust in anything unsigned.
- Signed `.rpm` files, on Rocky Linux 9 with dnf and rpm 4.16: with unsigned
  packages the script kept `gpgcheck=0` and said why; a package signed with
  `tools/linux/sign-rpm.sh` made it print `gpgcheck=1`; dnf refused a package
  changed after signing; the signed one installed by name; and the key rpm took
  for the check was gone afterward.

Not tested: a key with a passphrase, rpm 6 or dnf 5, and installing an arm64
package.

## A whole site with one token

A normal token enrolls one machine. To enroll many, open the portal's **Add a
device** page and choose "A token for many machines". Set how many machines it
may enroll (up to 100,000), how long it lasts (a day, a week, a month or ninety
days), which tags (labels for grouping machines) they get, and a name for it. The
token is shown once. Save it in a file your deployment tool can read, and install
every machine with the same command:

```
patchbreech install agent --portal https://portal.example --enroll-file /path/to/token
msiexec /i patchbreech-agent-<version>.msi /qn PORTAL=https://portal.example TOKENFILE=C:\path\token.txt
```

The token stops working when it reaches its number of machines or its last day.
The same page lists active tokens, who made each, how many machines it has
enrolled and has left, and lets you withdraw any of them at once. Machines already
enrolled stay enrolled. The portal keeps only a fingerprint (hash) of a token, so
it cannot show a lost one again: withdraw it and make another.

## One line, with the program fetched from the portal

Your portal can hand out the program, so that one line on a machine downloads and
installs it. With the token saved in a file on the machine, on Linux and FreeBSD:

```
curl -fsS https://portal.example/install.sh | sudo sh -s -- --enroll-file /path/to/token
```

On Windows, in PowerShell opened as administrator:

```
Invoke-WebRequest -UseBasicParsing https://portal.example/install.ps1 -OutFile install.ps1
powershell -ExecutionPolicy Bypass -File .\install.ps1 --enroll-file C:\path\token.txt
```

The script finds the right program for the machine, downloads it from the portal,
checks it against the portal's checksum and runs `patchbreech install agent` with
your options. `wget -qO-`, FreeBSD's `fetch -qo -` and `ftp -Vo -` on OpenBSD and
NetBSD work instead of curl. If your
portal's certificate comes from your own certificate authority, set
`PATCHBREECH_CA` to its file; the script and the agent then trust it. On Windows,
save the script before you run it, as shown: antivirus programs refuse a download
that runs without being saved.

To set this up, start the portal with `--programs <folder>`. The folder holds one
program per system, named `patchbreech-<system>-<processor>`
(`patchbreech-linux-amd64`, `patchbreech-windows-amd64.exe`). The container image
has such a folder at `/programs`, with Linux and macOS on amd64 and arm64, and
Windows, FreeBSD, OpenBSD, NetBSD, DragonFly BSD, illumos and Solaris on amd64.
Anybody who can reach the portal, signed in or not,
can then download:

| Address | What it is |
|---|---|
| `/download/<name>` | a program |
| `/download/sha256sums` | the SHA-256 checksum of each, readable by `sha256sum -c` |
| `/download/programs.signed` | the same checksums and the version, signed by patchbreech's makers |
| `/install.sh` | the script for every system but Windows |
| `/install.ps1` | the script for Windows |

The downloads contain no token and nothing of your portal's; everybody gets the
same program. The checksum comes from the same portal, so it catches a broken
download but cannot prove the portal is yours. HTTPS does that.

Tested by installing an agent this way from a real portal on Ubuntu 24.04
(systemd, curl), Alpine 3.20 (OpenRC, wget), FreeBSD 15 (rc.d, fetch) and Windows
11 with Microsoft Defender on. Each machine was enrolled, its service ran and
reported to the portal, and the installed program was the one the portal handed
out. A download changed after the portal made its checksum was refused, and
nothing was installed.

### Signed updates

A machine takes its first program from the portal on trust. Every later version
must be signed by patchbreech's makers, so somebody who takes over your portal
cannot put their own program on your machines. A new version without a signature
is shown as pending, with the reason, and is not installed.

The signed list names the version and each program's checksum. It is signed
twice, with ML-DSA-65 (FIPS 204), which a quantum computer is not known to break,
and with Ed25519, and both signatures must be valid. The public keys are in the
program (`internal/signed/keys.txt`), one in use and one in reserve. The container
image and release files include the list, and a release also has
`sha256sums.signed`, which covers the packages and installer. To check a download,
in a copy of the source code:

```
go run ./tools/sign check <folder>/sha256sums.signed <folder>
```

The programs can be rebuilt from the source byte for byte; the Dockerfile has the
command.

**If you build your own programs**, sign them with your own key and give your
agents the public half with `--update-keys`:

```
openssl rand -hex 64 >secret                # keep this safe, and off the portal
go run ./tools/sign key <secret >keys.txt   # goes to each agent
(cd programs && sha256sum patchbreech-*) >sums
go run ./tools/sign list 26.12.11 sums programs/programs.signed <secret
```

## A Mac looked after from the portal

This has not been tried on a Mac yet (patchbreech Personal has: see below). To try
it, save a token from
the portal's **Add a device** page in a file and run this as an administrator:

```
curl -fsS https://portal.example/install.sh | sudo sh -s -- --enroll-file /path/to/token
```

It downloads the program for the Mac's processor from the portal, checks it, puts
it at `/usr/local/bin/patchbreech`, enrolls the Mac and creates the launchd
service `com.patchbreech.agent`
(`/Library/LaunchDaemons/com.patchbreech.agent.plist`). Identity and log files are
under `/Library/Application Support/patchbreech`, and the program's output is in
`/var/log/patchbreech-agent.log`. To remove the service, run
`sudo patchbreech uninstall agent`.

The agent reports macOS's own updates and Homebrew's. Homebrew refuses to run as
root, so the agent runs it as the account that installed it. The program is not
signed or notarized: downloaded with curl it runs, but downloaded with a browser,
macOS refuses it until you allow it in System Settings.

## patchbreech Personal on a Mac

`patchbreech-personal-<version>.pkg` installs patchbreech on one Mac, for the
person who is signed in. It puts the program at `/usr/local/bin/patchbreech`,
starts it as a service, adds patchbreech to the Applications folder and puts the
fox in the menu bar. [HOME.md](HOME.md) says how to use and remove it.

The package is not signed by a developer Apple knows, so double-clicking it the
first time gives a warning and does not install. Apple's support page "Open a
Mac app from an unknown developer" (https://support.apple.com/guide/mac-help/mh40616/mac)
gives the way past it:

1. Double-click the package and close the warning.
2. Choose the Apple menu, then **System Settings**, then **Privacy & Security**.
3. Go down to **Security** and click **Open**.
4. Click **Open Anyway**. The button is there for about an hour after step 1.
5. Enter your password, then click **OK**, and follow the installer.

Only do this for a file you downloaded from the project's releases page.

To build the package yourself, run this on a Mac that has Go:

```
sh tools/macos/pkg.sh <folder to put it in>
```

## What is not here yet

- A Linux package repository run by the project: the one above is yours to build
  and serve.
- Packages for Alpine (`.apk`), Arch and FreeBSD.
- A signed Windows package.
