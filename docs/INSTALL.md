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

Every way below ends the same: a service named `patchbreech-agent` (or
`patchbreech-gateway`, `patchbreech-portal`) that the machine's own service
manager keeps running. Two systems name it their own way: FreeBSD,
`patchbreech_agent`, and macOS, `com.patchbreech.agent`.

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
| OpenWrt | a procd script in `/etc/init.d` | OpenWrt 24.10, on an emulated router |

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

### On OpenWrt

The agent's identity is in `/etc/patchbreech`, because all of `/var` is in
memory there; its log stays in memory, in `/var/log/patchbreech`, to spare the
flash. The program takes about 18 MB of the device's storage.

Installing a new release of OpenWrt writes over everything but settings. The
service, the identity and the files named by `--ca`, `--state` and `--targets`
are carried over, by a list in `/lib/upgrade/keep.d`. The program is not: some
devices put the settings through a small partition, and a program among them
could cut them short. The service fetches it again from the portal when the
device is back, and checks it against the portal's own sums. That needs a
portal that hands out programs (`--programs`, see docs/PORTAL.md). With one
that does not, copy the program back to `/usr/bin/patchbreech` by hand; the
service tries again every minute and says so in the system log.

## The portal in Docker

`tools/docker/compose.yaml` starts a portal with a database of its own from
the image of the newest release. The two files made first hold the
database's password, which nobody has to know:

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
front, as docs/PORTAL.md describes. The folder `secrets` is open to you alone and has
to stay so, because the two files in it can be read by whoever gets in.

To move to a new release, back the portal up first, because a newer version
can change what the database keeps and that goes one way:

```sh
docker compose exec portal /patchbreech portal backup --database-file /run/secrets/database /data/before-update
docker compose cp portal:/data/before-update .
docker compose pull && docker compose up -d
```

## Windows: an installer package

`patchbreech-agent-<version>.msi` installs without a window, which is what
Group Policy, Intune, Configuration Manager and every other deployment tool
want:

```
msiexec /i patchbreech-agent-<version>.msi /qn PORTAL=https://portal.example TOKENFILE=C:\path\token.txt
```

| Property | What it is |
|---|---|
| `PORTAL` | The portal's address. Needed with `TOKENFILE`. |
| `TOKENFILE` | A file that holds the enrollment token. Without it nothing is enrolled, which is right for a machine that is being upgraded. |
| `AGENTARGS` | What else the agent is started with, such as `--allow-scripts --allow-reboot` or `--proxy http://gateway.example:8481`. |

The token is read from the file by the agent itself: it is on no command
line and in no log of the installer. The package installs the program,
enrolls the machine, and installs the service `patchbreech-agent`, which
runs as the system account, starts with the machine and is started again a
minute after it stops. Removing the package removes the service and the
program and leaves the machine's identity.

**A package that cannot be removed or replaced.** Those of 26.12.9 to 26.12.13,
26.12.15, 26.12.17, 26.12.18, 26.12.20 to 26.12.23, 26.12.28, 26.12.29 and
26.12.31 have one of their steps in the wrong place: they install and work, and
Windows ends with error 2731 when one is to be removed or a newer one is put
over it. Run [`repair-installed.ps1`](../tools/windows/repair-installed.ps1)
once as an administrator; it puts that step right in the copy Windows keeps of
the installer, and changes nothing else:

```
powershell -ExecutionPolicy Bypass -File repair-installed.ps1
```

The package is built with `sh tools/msi.sh <folder>`, which needs `wixl`
from msitools. It is not signed yet. Proved on Windows 11 with Microsoft
Defender on: installed, enrolled a machine that had no identity, did work
for the portal, came back after being killed, stopped when told, and was
removed, with no detection.

If the folder already holds a `patchbreech.exe` that somebody put there by
hand, Windows Installer leaves that file alone and the installation fails.
Remove the file first.

## Linux: a .deb or an .rpm

`patchbreech_<version>_amd64.deb` and `patchbreech-<version>-1.x86_64.rpm`
(and the same for arm64) put the agent on a machine the way its own package
manager does, which is what Ansible, Puppet, a repository of your own and
every other way of managing Linux machines want:

```
apt install ./patchbreech_<version>_amd64.deb
dnf install ./patchbreech-<version>-1.x86_64.rpm
```

A package holds the program (`/usr/bin/patchbreech`), the service
`patchbreech-agent` for systemd, and an example of its settings. What the
agent is started with is in `/etc/patchbreech/agent.env`, which only root
can read:

```
PATCHBREECH_PORTAL=https://portal.example
PATCHBREECH_ENROLL_FILE=/etc/patchbreech/token
```

with a token from the portal's Add a device page in `/etc/patchbreech/token`.
The file has a line for each of the other settings (scripts, restarts, a
certificate authority, a gateway), commented out.

- **Settings first, then the package**: a deployment tool writes those two
  files and installs the package, and the package starts the agent, which
  enrolls the machine. Nothing else is run.
- **Package first**: installed where there are no settings, the package
  writes the example, starts nothing, and says what to do. Fill in the
  portal, add the token, and run `systemctl enable --now patchbreech-agent`.

A newer package replaces the program and starts a running agent again on
it; an agent that was stopped stays stopped, and the settings are never
overwritten. Removing the package stops the agent and leaves the settings
and the machine's identity, so installing it again brings back the same
device; `apt purge` removes those too. The token is read once, when the
machine is enrolled, and the file can be removed after.

A machine that already has an agent made by `patchbreech install agent`
keeps running that one, and the package says so: remove it with
`patchbreech uninstall agent` to run the package's in its place.

The packages are built with `sh tools/packages.sh <folder>`, which needs
`dpkg-deb` for the one kind and `rpmbuild` for the other. Given the ID of
a GnuPG key of yours after the version, as in
`sh tools/packages.sh <folder> "" <signing key>`, it signs each `.rpm` with
rpm's own tool, `rpmsign`, which then has to be installed (the package
`rpm-sign` where dnf is used); `sh tools/linux/sign-rpm.sh <signing key>
<package>` does the same to a package that is built already. A `.deb` is
not signed either way, which is Debian's own way: apt trusts a package by
the signed index of the repository it came from, the next section, and
signatures inside single packages are not in general use there. Signing
an `.rpm` with `tools/linux/sign-rpm.sh` is proved on Rocky Linux 9 with
rpm 4.16, as the next section says, and `tools/packages.sh` signing as
it builds, which runs the same script, on Ubuntu 24.04 with rpm 4.18:
given a key it built the packages of both architectures, and rpm holding
that key alone found each `.rpm` signed with it; given none it signed
nothing. If a package cannot be signed it is taken out of the folder and
the script says what was built before it and what was not, which has
happened on no machine yet. Proved on Ubuntu 24.04 (the `.deb`) and Rocky Linux 9.4 (the `.rpm`), both on amd64: installed bare, enrolled with a portal named, replaced by a newer package, removed, installed again over its settings and taken off. The arm64 packages are built the same way and have been installed nowhere.

## Linux: a repository of your own

So that `apt install patchbreech` and `dnf install patchbreech` work, and
the upgrades after them come with every other update, the packages go in a
repository on a web server of your own:

```
sh tools/repository.sh <folder of packages> <folder to make the repository in> [signing key]
```

makes `apt/` for Debian and Ubuntu (the packages in `pool/`, the index and
its checksums in `dists/stable/`) and `rpm/` for dnf and yum (the packages
and `repodata/`) in the second folder, which any web server can serve as
files. It needs `apt-ftparchive` (in the package `apt-utils`) for the one
and `createrepo_c` for the other, and makes the repository of whichever it
has, or of whichever kind of package the folder holds. The repository is
made again from the folder of packages each time: to publish a newer
version, add its packages to that folder and run the same command.

At the end it prints what a machine needs, with the address from
`REPOSITORY_URL` in the environment. For apt, the file
`/etc/apt/sources.list.d/patchbreech.sources`:

```
Types: deb
URIs: https://packages.example/apt
Suites: stable
Components: main
Signed-By: /etc/apt/keyrings/patchbreech.asc
```

and for dnf, `/etc/yum.repos.d/patchbreech.repo`:

```
[patchbreech]
name=patchbreech
baseurl=https://packages.example/rpm
enabled=1
gpgcheck=0
repo_gpgcheck=1
gpgkey=https://packages.example/rpm/patchbreech.asc
```

- **Signed**, with the ID of a GnuPG key of yours as the third argument:
  the apt index is signed both ways apt reads (`InRelease`, and
  `Release.gpg` beside `Release`), the dnf index is signed
  (`repodata/repomd.xml.asc`), and the public key is put in each repository
  as `patchbreech.asc`. A machine that uses apt is given the key as the
  file that `Signed-By` names (make `/etc/apt/keyrings` if the system has
  none); dnf fetches it from `gpgkey` when it first needs it. The
  script makes no key: it signs with one you hold, and stops if you do not.
  It looks where GnuPG keeps your keys, or in the folder `GNUPGHOME` names.
- **Not signed**, with no key named: the script says so once, and the lines
  it prints are the ones that make a machine accept that, `Trusted: yes`
  in place of `Signed-By` for apt, and `repo_gpgcheck=0` with no `gpgkey`
  for dnf. Without `Trusted: yes` apt refuses a repository that is not
  signed. Use this only where the path to the web server is one you trust.

What is signed here is the index, which holds the checksum of every
package. For apt that is all there is to sign. For dnf each `.rpm` can
carry a signature of its own as well, which `tools/packages.sh` gives it
when it is given the key: the script then asks rpm itself whether every
`.rpm` in the repository is signed with the key that signs the index, and
only if so prints `gpgcheck=1`, which has dnf check each package. With one
package that is not, or that was changed since, it prints `gpgcheck=0` as
above and says why in a sentence; a system set to refuse every package
without a signature of its own will refuse those.

Proved for a repository that is not signed, by `tests/repository.sh`: on
Ubuntu 24.04 with apt and on Rocky Linux 9 with dnf, the package was
installed by name from the repository, and the usual upgrade moved to a
newer package once it was published. apt refused the repository until it
was told to trust it unsigned, as it should. The same test goes on to a
signed repository, on the same two systems, with a key it makes for
itself and keeps apart from the account's own: a signed index that was
changed afterward was refused by apt and by dnf, and the package was then
installed by name with the machine told to trust nothing unsigned. Not
proved: a key that has a passphrase, and arm64.

The `.rpm` packages signed themselves are proved too, by the same test on
Rocky Linux 9 with dnf and rpm 4.16: with the packages not signed the
script kept `gpgcheck=0` and said why; a package signed with
`tools/linux/sign-rpm.sh` made it print `gpgcheck=1`; a package changed
after it was signed was refused by dnf and not installed; the package as
it was signed was installed by name; and the key rpm took to check it
with was gone at the end. Not proved: a key that has a passphrase, rpm 6
or dnf 5, and an arm64 package installed anywhere.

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

## One line, with the program fetched from the portal

A portal started with `--programs <folder>` hands out the program to
machines that do not have it. The folder holds the program built for each
system, named `patchbreech-<system>-<processor>` (`patchbreech-linux-amd64`,
`patchbreech-windows-amd64.exe`); the container image has such a folder at
`/programs`, for Linux and macOS on amd64 and arm64, FreeBSD on amd64 and Windows on
amd64. The portal then serves, to anybody who can reach it, signed in or
not:

| Address | What it is |
|---|---|
| `/download/<name>` | a program |
| `/download/sha256sums` | the SHA-256 sum of each, as `sha256sum -c` reads them |
| `/download/programs.signed` | the same sums and the version, signed by the program's makers |
| `/install.sh` | a script for Linux and FreeBSD |
| `/install.ps1` | a script for Windows |

A script works out which program the machine needs, fetches it from the
portal, checks it against the portal's sum, and runs `patchbreech install
agent` against that portal with whatever you gave it. With the token in a
file on the machine:

```
curl -fsS https://portal.example/install.sh | sudo sh -s -- --enroll-file /path/to/token
```

In PowerShell opened as administrator:

```
Invoke-WebRequest -UseBasicParsing https://portal.example/install.ps1 -OutFile install.ps1
powershell -ExecutionPolicy Bypass -File .\install.ps1 --enroll-file C:\path\token.txt
```

The script is saved and then run, as two lines. Running a download without
saving it is what an attack does, and antivirus products refuse it.

The token is given in a file, because the script itself arrives on
standard input. `wget -qO-` and FreeBSD's `fetch -qo -` work in place of
curl. Set `PATCHBREECH_CA` to a certificate authority file when the
portal's certificate is from an authority of your own; the script then
trusts it for the download and the agent for everything after.

### Signed updates

The first program comes from the portal, and the machine has only the
portal's word for it. Every one after that has to be signed. An agent
takes a new version of itself only from a list its makers signed, which
names the version and the sum of each program, so somebody who took over
your portal cannot hand your machines a program of their own. A version
that is not signed is shown as pending, with the reason, and is not
installed.

Each list is signed twice: with ML-DSA-65 (FIPS 204), which a quantum
computer is not known to break, and with Ed25519. Both have to hold. The
public keys are in the program (`internal/signed/keys.txt`), one in use
and one in reserve. The container image and the files of a release carry
the list; a release also has `sha256sums.signed`, which covers the
packages and the installer. To check a download, in a copy of the source:

```
go run ./tools/sign check <folder>/sha256sums.signed <folder>
```

The programs can be built again from the source, byte for byte; the
Dockerfile has the command.

**If you build your own**, sign them with a key of your own, and tell your
agents its public half with `--update-keys`:

```
openssl rand -hex 64 >secret                # keep this safe, and off the portal
go run ./tools/sign key <secret >keys.txt   # goes to each agent
(cd programs && sha256sum patchbreech-*) >sums
go run ./tools/sign list 26.12.11 sums programs/programs.signed <secret
```

No token and nothing of the portal's is in what is handed out: it is the
program, which is the same for everybody. The sum is fetched from the same
portal as the program, so it catches a download that was cut short or
damaged, and not a portal that is not yours: that is what HTTPS is for.

Proved by installing an agent this way from a real portal on Ubuntu 24.04
(systemd, downloading with curl), Alpine 3.20 (OpenRC, wget), FreeBSD 15
(rc.d, fetch) and Windows 11 with Microsoft Defender on: each machine was
enrolled, its service ran and reported to that portal, and the program
installed was the one the portal handed out. A download changed after the
portal summed it was refused and nothing was installed.

## macOS: built, and not yet proved

The agent for macOS is written and has run on no Mac. Trying it is the
same one line as on Linux, as an administrator, with a token from the
portal's Add a device page in a file:

```
curl -fsS https://portal.example/install.sh | sudo sh -s -- --enroll-file /path/to/token
```

It fetches the program for the Mac's processor from the portal, checks its
sum, puts it at `/usr/local/bin/patchbreech`, enrolls the Mac and makes
the service `com.patchbreech.agent` of launchd
(`/Library/LaunchDaemons/com.patchbreech.agent.plist`). The agent's
identity and its log files are under
`/Library/Application Support/patchbreech`, and what it prints is in
`/var/log/patchbreech-agent.log`. `sudo patchbreech uninstall agent`
takes the service out again.

It reports macOS's own updates and Homebrew's. Homebrew refuses to run as
root, so the agent runs it as the account that installed it. The program
is not signed or notarized: fetched by curl it runs, and downloaded with a
browser macOS will refuse it until it is allowed in System Settings.

## What is not here yet

- A repository of the Linux packages that the project hosts: the one above
  is yours to build and serve.
- Packages for Alpine (`.apk`), Arch and FreeBSD.
- A signed Windows package.
