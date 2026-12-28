# Vulnerabilities and the inventory

patchbreech looks for more than updates. This manual explains what it tells you about
security problems, about your devices and about the software on them.

## Vulnerabilities: what the pending updates fix

The Vulnerabilities page lists the known security problems (CVEs) that your waiting
updates would fix. For each one it shows how serious it is, which updates fix it and
which devices still need them. Use it when somebody asks: "Are we affected by this
one, and where?"

The information comes from whoever publishes the update. If the publisher says
nothing, patchbreech shows nothing instead of guessing:

| Update type | Where what it fixes comes from | Rated |
|---|---|---|
| dnf | The advisories in the repositories the machine already uses | yes |
| zypper | The patches in the repositories the machine already uses | yes |
| apt | Each pending package's own changelog, between the installed version and the new one. A kernel, which arrives as new packages, is read from the changelog of what the update brings | no |
| apk | Alpine's published security database for the machine's release | no |
| pacman | Arch's security tracker: an update fixes what the tracker says the installed version is affected by and the new one is at or past the fix of | yes |
| pkg | FreeBSD's list of published problems: what the installed version is open to and the new one is not | no |
| Windows Update | What Windows Update itself says about an update, which it does for some updates and not for others | yes |

Changelogs come over the network, and a machine with many updates
pending has more of them than one check reads: a check reads for a minute
and leaves the rest for the next. An agent keeps what it has read in a file
beside its identity, for thirty days, so that restarting the agent or the
machine does not make its next report name fewer fixes than the one before.
A place that asked for several and got none is left alone for half an hour,
and only that place: one container that cannot reach them says nothing about
the machine it runs on.

Most images have no certificates, so a container cannot fetch a changelog
over TLS. Its apt says where the changelog is, and the agent fetches it. An
agent opens only the two addresses where Debian and Ubuntu publish theirs
(`metadata.ftp-master.debian.org` and `changelogs.ubuntu.com`), whatever a
container names. What another publisher's packages fix is not read there.

So two things are not on the page, and it says so itself: a vulnerability
nobody has published a fix for, and what an update fixes when its publisher
does not say. A rating is the publisher's own word (critical, important,
moderate, low); a vulnerability nobody rated is shown as not rated, never as
low. Installing the updates is what clears the page.

## Inventory: what you have, and what is on it

With each scan an agent also reports the machine itself and everything
installed on it. A device with no agent is read the same way over SSH by
the agent that looks after it.

| Inventory | What is in it |
|---|---|
| **Devices** | Who made it, its model and serial number, whether it is a guest and of what, its system and version, kernel, firmware, processor, cores, memory, each disk and its size, each network interface with its hardware address and its addresses, when it last started, and when it was first and last seen. |
| **Software** | Every installed package with its version: apt, rpm (dnf and zypper, with its epoch when it has one), apk, pacman, opkg, pkg, snap, flatpak, and on Windows every program in the list of installed programs. One line for each name, with the versions in use and the devices that have it, so a name with two versions in use stands out. |
| **Containers** | For every running container: its name, image, the system it is built on and every package in it, read the same way as the machine's own. Read only, as an unprivileged user, and a container with no shell is reported as such. An agent reports it with each scan and `patchbreech scan` prints it; `--no-inside` turns it off, and `--no-inside-updates` only the question what is out of date in there. The Containers page shows it. |

Both search as you type a name, a serial number or an address and press
Search, both download as a spreadsheet, and a device's own page shows its
hardware and links to its software. A device's software is kept in a table
of its own in the database, so thousands of packages on every device cost
the portal nothing until somebody looks.

What it reads is names, versions, sizes and addresses: no setting, no file
and no secret. Not in it yet: container images that are not running, and
software installed outside a package manager on Linux.

### Containers: what runs where, and what is inside

The Containers page lists every container that was running on a device when
it last reported: its name, its device, the image it runs from, the system
that image is built on with its version, how many packages are inside, and
when the agent last read it. A container that could not be read says so in
the same place, with the reason in words: no shell in it, a shell and no
package manager, or something that stopped the reading, such as the
container being paused. Opening a container shows its packages and their
versions.

It narrows by device, by system, to those that could not be read, and by a
piece of text, which is looked for in the names of containers, images,
systems and devices and then among the packages inside, so that searching
for a package's name finds the containers that hold it and shows the
version each has. It is read three hundred at a time. The spreadsheet has a line for each package
of each container, and one line for a container with none listed. A
device's own page says how many containers it runs and leads here.

It also says what is out of date inside. Once a day the agent makes a
second container of each image, which only waits, in the network of the one
that runs. There the package manager of the image's own system fetches its
lists and says what it has a newer version of, and so do pip, npm and gem
where the image has them, and the second container is removed. Nothing is written in the running one. A container's page
lists those packages, what each fixes, and what helps: the container's own
update when a newer image is there, or a new build of the image. Where the
lists cannot be fetched from the container's network, the page says that it
is not known. `--no-inside-updates` turns this off.

Between a known hole and a newer image there can be days. For those, a job
or a policy that names the kind `container-packages` updates the packages
inside a running container in place, with its own system's package manager,
and starts it again. That is a stopgap: the container's page says when it
was done, and when the container has since been made again from the same
image, that the patch is lost. Nothing does this without naming the kind.

What is compiled into a program no package manager knows, and an image of a
single Go program has nothing else in it. So the agent also reads the
programs that run in each container: the modules of a Go program and the Go
version it was built with, and the libraries packed in a jar or `.war` or
named by a Java program's class path. Something
newer exists for nearly all of them all the time, and only the program's
maker can take it. What is listed is therefore what has to be mended: the
libraries with a published vulnerability, with the version that mends it.
The agent asks the open vulnerability database at `api.osv.dev` for that,
once a day for each image. It sends the names and versions of the libraries
and nothing of the machine, the container or the image. `--osv` names
another address that answers in the same way, and `--osv ""` asks nobody.

Many jars do not say what they are: those Gradle builds, the ones of Spring
among them. Of such a jar the agent sends the checksum to the open index of
published packages at `api.deps.dev`, which says which library and version
it is. A jar that was never published, such as the program itself, is not
known there and is left out. `--jar-index` names another address, and
`--jar-index ""` asks nobody.

It is for whoever may read the inventory. A device appears here once its agent, 0.32.0 or later, has found a
container engine on it; proved with Docker, and with containers built on
Alpine and Ubuntu.
