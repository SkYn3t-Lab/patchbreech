# Vulnerabilities and the inventory

patchbreech looks for more than updates. This manual explains what it tells you about
security problems, about your devices and about the software on them.

A *device* is a machine the portal (patchbreech's website) looks after. It usually
has the *agent*, a small program that finds and installs updates.

## Vulnerabilities: what the pending updates fix

The **Vulnerabilities** page lists the known security problems (CVEs) that your
waiting updates would fix. For each one it shows how serious it is, which updates
fix it and which devices still need them. Use it when somebody asks: "Are we
affected by this one, and where?" Installing the updates clears the page.

The information comes from whoever publishes the update. If the publisher says
nothing, patchbreech shows nothing; it does not guess:

| Update type | Where the information comes from | Has a severity rating |
|---|---|---|
| dnf | The advisories in the repositories the machine already uses | yes |
| zypper | The patches in the repositories the machine already uses | yes |
| apt | The changelog of each waiting package, between the installed version and the new one. A new kernel arrives as new packages, so its fixes are read from the changelog of what the update brings | no |
| apk | Alpine's published security database for the machine's release | no |
| pacman | Arch's security tracker: an update fixes a problem when the installed version has it and the new version includes the fix | yes |
| pkg | FreeBSD's list of published problems: those that affect the installed version and not the new one | no |
| freebsd-update (the FreeBSD base system) | The same list, asked about the system and its kernel as they are and as they will be after the update. It needs `pkg` on the machine, which fetches the list | no |
| Windows Update | What Windows Update says about an update; it does so for some updates only | yes |

The rating is the publisher's own word: critical, important, moderate or low. A
vulnerability nobody rated shows as "not rated".

What an update fixes when its publisher does not say is not listed.
Vulnerabilities that nobody has published a fix for are listed separately, below,
for Debian and Ubuntu.

### Known, and nobody has published a fix yet

The Vulnerabilities page and each device's page also list, under this heading,
the vulnerabilities your Debian and Ubuntu devices have and cannot yet update
away. There is nothing to install for them, so they are never counted as pending,
no deadline, goal, policy or job includes them, and they never make a device look
out of date. Each line shows the rating, what the publisher says, the source
package (the package that the installed packages are built from, for example
`openssl` for `libssl3`) and the devices that have it.

The list comes from the publisher's own words:

| Publisher | Shown as open | Not shown |
|---|---|---|
| Debian (security tracker) | status `open` | status `resolved`, `undetermined`; urgency `unimportant` |
| Ubuntu (OVAL files) | "might be affected and may need fixing" | what Ubuntu calls not-affected, DNE ("does not exist") or ignored, which its files do not list as needing a fix |

**Ubuntu's data does not list vulnerabilities of its kernels that have no fix
yet, so they are missing here.** An Ubuntu device with none listed for its kernel
can still have some. Debian's tracker does list them.

A vulnerability that is fixed only for Ubuntu Pro (`esm-apps`) is not listed: a
fix has been published. Ubuntu's `negligible` priority is rated low here, and
Debian's `not yet assigned` urgency is shown as not rated.

It covers Debian 11 to 14 and Ubuntu 18.04, 20.04, 22.04, 24.04, 25.04, 25.10 and
26.04. No other system is covered. What is inside containers is not included.
A device whose agent is older than this version is matched by package names, so
packages whose source has another name are missed. The counts across all devices
are made again every hour. Until the data has been fetched once, after a start,
the list is empty.

The API lists them with `GET /api/v2/vulnerabilities?fix=none`.

### Changelogs

For apt, the agent downloads changelogs. If a machine has many waiting updates,
one check reads changelogs for one minute and leaves the rest for the next check.
The agent keeps what it read for thirty days, so a restart does not make the next
report show fewer fixes. If six changelog downloads fail and none succeeds, the
agent stops trying for half an hour. It counts this separately for the machine
and for each container, so one that cannot download does not hold up the others.

Most container images cannot download changelogs themselves, so the agent
downloads them for containers. It only opens the addresses where Debian and Ubuntu
publish theirs (`metadata.ftp-master.debian.org` and `changelogs.ubuntu.com`).
For packages from other publishers, fixes are not listed for containers.

## Inventory: what you have, and what is on it

With each scan, the agent reports the machine and everything installed on it. A
device without an agent is read the same way over SSH by another device's agent.

| Inventory | What is in it |
|---|---|
| **Devices** | Maker, model and serial number, whether it is a virtual machine and on what, system and version, kernel, firmware, processor, cores, memory, each disk and its size, each network interface with its hardware address and IP addresses, when it last started, and when it was first and last seen. |
| **Software** | Every installed package with its version: apt, rpm (dnf and zypper, with the epoch if it has one), apk, pacman, opkg, pkg, snap, flatpak, and on Windows every program in the list of installed programs. There is one line per name, showing the versions in use and which devices have each, so two versions of one program stand out. |
| **Containers** | For each running container: its name, image, the system it is built on and every package in it. |

On the Devices and Software pages, type a name, serial number or address and press
**Search**. You can download both as a spreadsheet. A device's own page shows its
hardware and links to its software.

patchbreech reads names, versions, sizes and addresses, and no settings, files or
secrets. It does not yet list container images that are not running, or software
installed outside a package manager on Linux.

### Containers: what runs where, and what is inside

The **Containers** page lists every container that was running when its device
last reported: name, device, image, the system and version the image is built on,
the number of packages inside, and when it was last read. Open a container to see
its packages and versions. Containers are read as an unprivileged user and are not
changed. If one could not be read, the page says why: no shell in it, a shell but
no package manager, or something that stopped the reading, such as a paused
container.

You can filter by device, by system, to containers that could not be read, or by
text. The text is searched in container, image, system and device names and then
in package names, so searching for a package shows which containers have it, with
each version. The page shows 300 at a time. The spreadsheet has one line per
package per container, and one line for a container with no packages listed. A
device's page shows how many containers it runs and links here.

A device appears here once its agent (version 0.32.0 or later) has found a
container engine on it. This has been tested with Docker, and with containers
built on Alpine and Ubuntu. Anybody who may read the inventory can see this page.

To turn off reading inside containers, start the agent with `--no-inside`. The
command `patchbreech scan` also prints what is inside.

### Updates inside containers

The page also shows what is out of date inside each container. Once a day, the
agent starts a second copy of each image, which only waits, on the same network as
the running container. In it, the image's own package manager fetches its package
lists and reports newer versions, and so do pip, npm and gem if the image has
them. The copy is then removed, and nothing is written in the running container.

A container's page lists these packages, what each update fixes, and what you can
do: update the container, if a newer image is available, or build a new image. If
the lists cannot be fetched from the container's network, the page says that it is
not known. `--no-inside-updates` turns this check off.

The container's page also says how many known vulnerabilities inside it have a
fix published. Which of them a newer image fixes is not known before you update the
container: a registry, the server an image is downloaded from, does not list the
packages in an image. The device's next report after the update shows what is left.
Images that have only `microdnf` (for example `ubi-minimal`) do not say which
vulnerabilities their updates fix, so none are counted for them.

A newer image may take days to arrive. Meanwhile, a job or a policy (a job that
repeats by itself) that includes the kind `container-packages` can update the
packages inside a running container, with the image's own package manager, and
restart it. This is temporary: if the container is later created again from the
same image, the patch is lost, and the container's page says so. It also says when
the patch was done. This happens only if you name that kind.

### What flatpak, snap, winget and opkg updates fix

For flatpak, the vulnerabilities an update fixes are read from the store
information of the program (AppStream data). Only publishers who write them
there are covered, so an update with no vulnerabilities listed may still fix
some.

Nobody publishes, in a form a program can read, which vulnerabilities a snap
update, a winget update or an OpenWrt opkg update fixes, so none are shown for
them.

### Lockfiles of projects

A lockfile records exactly which versions of which libraries a project uses. Name
the folders that hold your projects when you start the agent, for example
`--lockfiles /srv/app:/home/alice/code` (on Windows separate them with `;`), and
patchbreech reads `package-lock.json`, `requirements.txt` (lines pinned with
`==`), `Pipfile.lock`, `poetry.lock`, `uv.lock`, `Cargo.lock`, `go.mod` and
`Gemfile.lock` in them. Each library with a known vulnerability that a newer
version fixes is listed, with the file it is in. patchbreech never changes a
project's files and runs nothing from a project: you update the library yourself.

The names and versions of the libraries, including any private ones, are sent to
the vulnerability database at `api.osv.dev`, or the address given with `--osv`.
With `--osv ""` nothing is sent and no vulnerabilities can be found.

### Libraries inside programs

Some software is built into a program and does not show in any package list, such
as the libraries in a Go or Java program. The agent also reads the programs that
run in each container: a Go program's modules and the Go version it was built
with, and the libraries packed in a jar or `.war` file or named in a Java
program's class path.

The page lists only the libraries that have a published vulnerability, with the
version that fixes it. Only the program's maker can apply such a fix.

To find these, the agent asks the open vulnerability database at `api.osv.dev`
once a day for each image. It sends only the names and versions of the libraries,
and nothing about your machine, container or image. `--osv` sets another address
that answers the same way, and `--osv ""` turns this off.

Many jar files don't say which library they are, for example those built by Gradle
or from Spring. For these, the agent sends the file's checksum to the open package
index at `api.deps.dev`, which names the library and version. A jar that was never
published, such as your own program, is not known there and is left out.
`--jar-index` sets another address, and `--jar-index ""` turns this off.
