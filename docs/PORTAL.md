# Using the portal

patchbreech keeps the software on your computers and servers up to date. In
patchbreech Managed you see and control all of them from one website, the
**portal**. This manual explains how to start it, add machines to it and use
its pages.

A few words are used all through this manual:

- **Portal**: the website. It runs on one server of yours.
- **Agent**: a small program on each machine. It looks for waiting updates,
  tells the portal, and does the work the portal sends.
- **Device**: one machine as the portal lists it.
- **Gateway**: an optional helper for machines that cannot reach the internet
  themselves. See [Machines with no direct way out](#machines-with-no-direct-way-out).
- **Job**: work you plan for some devices, such as installing updates tonight.
- **Policy**: a standing rule that installs updates by itself, again and again.
- **Tag**: a label on devices, so that you can work on a group of them.

## Starting the portal

You need one machine for the portal and a PostgreSQL database for it.

**1. Put the database's address in a file.** The address holds a password, and
patchbreech takes secrets from files only (see [Secrets](#secrets)). It looks
like this:

```
postgres://user:password@host:5432/name?sslmode=verify-full
```

**2. Start the portal:**

```sh
# On the machine that will hold the portal, with a PostgreSQL database for it:
./patchbreech portal --listen 127.0.0.1:8480 --data /var/lib/patchbreech-portal \
  --database-file /etc/patchbreech/database
```

The variable `PATCHBREECH_DATABASE_FILE` can name the file in place of
`--database-file`. The portal creates its tables when it starts.

**3. Sign in.** On its first start the portal writes an **administrator token**
(a long random code that signs you in) to the file `admin-token` in its data
folder. Open the portal in a browser and sign in with it. Then make
[accounts](#accounts-and-roles) for the people who will use it.

With `--listen 127.0.0.1:8480` only the same machine can open the portal. For
other people and for agents it has to be reached over HTTPS: give the portal
a certificate (`--tls-cert` and `--tls-key`), or put a reverse proxy (a web
server that passes requests on, such as nginx) in front of it and add
`--behind-proxy`. [Portal options](#portal-options) explains both. To run the
portal as a service that starts with the machine, or in Docker, see
[INSTALL.md](INSTALL.md).

### About the database

- By default the connection is encrypted and the database server has to show a
  valid certificate (`sslmode=verify-full`).
- The portal refuses `sslmode=require` on its own, because it encrypts without
  proving which server answers. Use `verify-full`, or also say what
  `channel_binding` is to be.
- Only one portal at a time writes to a database.
- While the database cannot be reached, pages answer with error 503, and agents
  send again what was not taken.
- The data folder holds the log files and the administrator token file.
  Everything else is in the database. If `--data` names the folder of an older
  portal that kept its data in files, and the database is empty, the portal
  copies the files into the database once.
- [BACKUP.md](BACKUP.md) says how to back up a portal, restore it and move it.

### If you lose the administrator token

If the token is lost and no admin account is left to sign in with, stop the
portal and run `patchbreech portal new-admin-token <file>` with the database's
address. It writes a new token to that file and ends the old one.

## Adding machines

1. In the portal, open **Devices** and choose **Add a device**. The page makes
   a token (a code that lets a machine join) and shows the command to run.
2. Run it on the machine. For example:

```sh
echo <token> | patchbreech install agent --portal https://portal.example --enroll-file -
```

This installs the agent as a service (a program that starts with the machine).
The `-` means the token is read from what is piped in, so it does not show in
the machine's list of running programs. `--enroll-file /path/to/file` reads it
from a file. A token adds one machine and lasts a day, unless you
[make one for many machines](#installing-it-on-one-machine-or-ten-thousand).

The agent then scans the machine, reports what is waiting to be updated, and
does so again every hour (change this with `--interval`). The portal lists
every device with the time it last reported, what is waiting on it, how much of
that fixes security problems, and whether it needs a restart. A device that
misses two scans is shown as having **stopped reporting**.

### Installing it, on one machine or ten thousand

Whichever way you choose, the result is the same: the agent is a service that
starts with the machine and is started again if it stops, and the machine is on
the Devices page.

**One token for a whole site.** On the **Add a device** page, make a token that
adds as many machines as you say (up to 100,000). You choose how long it lasts
(a day, a week, a month or ninety days) and which tags each machine gets. The
page lists the tokens in force with how many machines each has added, and lets
you withdraw one at once. Put the token in a file that your deployment tool can
read. Every way below takes it from that file.

**One line, nothing to copy over.** The portal can hand out the program itself.
It does so when it is started with `--programs`. On Linux and FreeBSD:

```
curl -fsS https://portal.example/install.sh | sudo sh -s -- --enroll-file /path/to/token
```

On Windows, in PowerShell opened as administrator:

```
Invoke-WebRequest -UseBasicParsing https://portal.example/install.ps1 -OutFile install.ps1
powershell -ExecutionPolicy Bypass -File .\install.ps1 --enroll-file C:\path\token.txt
```

The script works out which program the machine needs, downloads it from your
portal, checks it against the portal's SHA-256 checksum, and installs it.

**A package, for the deployment tool you already use.**

| For | Package | Installed by |
|---|---|---|
| Debian, Ubuntu and relatives | `patchbreech_<version>_amd64.deb`, `_arm64.deb` | apt, Ansible, Puppet, your own repository |
| Red Hat's family | `patchbreech-<version>-1.x86_64.rpm`, `.aarch64.rpm` | dnf, Ansible, Puppet, Satellite, your own repository |
| Windows | `patchbreech-agent-<version>.msi` | Group Policy, Intune, Configuration Manager |

`tools/repository.sh` builds a package repository of your own. Give it a key and
it signs the repository, and each `.rpm` package too, so that dnf checks the
package as well as the repository's list.

Your deployment tool writes the portal's address and the token to two files and
installs the package. The package starts the agent, which adds the machine to
the portal. On Windows it is one command that opens no window:

```
msiexec /i patchbreech-agent-<version>.msi /qn PORTAL=https://portal.example TOKENFILE=C:\path\token.txt
```

**One command, if the program is already on the machine.** It installs any part
(agent, gateway or portal) as a service:

```
patchbreech install agent --portal https://portal.example --enroll-file token.txt
```

Each way has been tested by installing a real agent:

| Way | Tested on |
|---|---|
| One line from the portal | Ubuntu 24.04, Alpine 3.20, FreeBSD 15, and Windows 11 with Microsoft Defender on |
| `.deb` | Ubuntu 24.04, with apt |
| `.rpm` | Rocky Linux 9.4, with dnf |
| `.msi` | Windows 11 with Microsoft Defender on |
| `patchbreech install` | Ubuntu 24.04 (systemd), Alpine 3.20 (OpenRC), FreeBSD 15 (rc.d), Windows 11 (a Windows service) |

Still missing: the project runs no package repository (you build your own from
the packages), the Windows package is not signed, and the arm64 packages have
been built but never installed anywhere. [INSTALL.md](INSTALL.md) has every
option.

## The pages

The menu on the side has eight entries. Some have more pages, shown as tabs at
the top. You only see what your role allows you to use.

| Menu entry | Pages in it |
|---|---|
| Dashboard | Dashboard |
| Devices | Devices, and each device's own page |
| Patches | Patches, Not covered, Held, Vendor releases, Vulnerabilities, Patching times |
| Inventory | Assets, Software, Containers, End of support, Software rules |
| Jobs | Jobs, Policies, Scripts, Package checks |
| Tags | Tags |
| Reports | Reports |
| Admin | Settings, Sign-in providers, Webhooks, Accounts, Roles, Activity, Logs |

Your own account page is behind your name. Most lists can be downloaded as a
spreadsheet. Where a page shows a count of devices, click it to see exactly
those devices.

### Signing in

Sign in with your account's name or email address and your password, plus a
code if your account has a second factor (see
[Accounts and roles](#accounts-and-roles)). Tick the box to stay signed in on
that browser. If your organization has connected an identity provider (the
service where you already sign in to work), and you have connected your account
to it, one button signs you in. The other side of the switch on the sign-in
page takes the administrator token.

### The Dashboard page

The Dashboard shows where your machines stand and how that has changed.

**Now:** how many devices are up to date, have updates or security fixes
waiting, need a restart or have stopped reporting, and what the jobs of the
last week did. A device that has stopped reporting is counted only as that. Its
old report does not count toward the other numbers.

**Over a month, a quarter or a year:**

- the share of your devices that is up to date, and the share with no security
  fix waiting;
- how long updates waited before they were gone from a device, by how serious
  their publisher rated them;
- how many published vulnerabilities (known security holes) had a fix waiting;
- what your jobs installed and what failed.

It also shows what is waiting by kind of update and by system, and how each tag
of a group you choose (every site, say) stands and compares with before. You
can download the numbers as a spreadsheet.

### The Devices page

Find a device, see what it is missing and which tags it has, add a new one, and
download the devices you found as a spreadsheet. Sort the list by name, by the
one silent longest, or by the most waiting. Tick several devices, or all that a
search leaves, to check them for updates, add or remove a tag, or make a job
for them.

### A device's own page

- Tick updates and install them, or install only the security fixes, or
  everything.
- Check for updates again, or restart the device.
- Run a saved script.
- Set its tags and see the work it has done.
- **Packages** opens everything installed on it, with the waiting update beside
  each package. Tick packages to update them.

### The Patches page

Every waiting update across all devices, security fixes first. Each is marked
with what installing it takes (see "routine" and the other marks under
[What you can do from the portal](#what-you-can-do-from-the-portal)) and with
how many devices need it. Filter by that mark, tick some updates and install
them now on every device that needs them, or turn them into a job.

The other pages of this menu entry are [Not covered](#what-nothing-installs),
[Held](#what-is-never-to-be-installed),
[Vendor releases](#programs-from-their-makers-release-page),
Vulnerabilities (below) and
[Patching times](#deadlines-and-how-long-patching-takes).

### The Vulnerabilities page

Every published vulnerability that a waiting update fixes, the most serious and
most widespread first, with the updates that fix it and how many devices still
wait. The information comes from each update's own publisher.

Vulnerabilities that attackers are known to use, according to the list that
[CISA publishes](#vulnerabilities-that-attackers-use), come first and are marked
**exploited in the wild**, here, on the Patches page and on a device's page.
Each also has a score for
[how likely it is to be attacked](#how-likely-a-vulnerability-is-to-be-attacked)
in the next 30 days, and you can sort by that.

### The Inventory pages

- **Assets:** find a device by maker, model, serial number, system or address.
- **Software:** find a program by name across all devices, with the versions in
  use, how many devices have it and on how many an update waits. **Update
  everywhere** makes a job for those devices. If a package's updates go by more
  than one name (two processor types, or two branches of a flatpak), each name
  has its own count and button.
- **Containers:** see which containers run on which device, from which image,
  what system each is built on, how many packages are inside, and which could
  not be read and why. Open one to see its packages and versions. Filter by
  device, system or name (a package's name too).
- **End of support:** devices that run a system its publisher no longer
  supports, will within half a year, or that cannot be placed, each with the
  date, the days left and the publisher's own page.
- **Software rules:** say what must not be installed, what must be, and what
  must be at least a certain version, on all devices or on those with one tag.
  The page shows which devices break each rule and which could not be checked.
  A rule only reports. It changes nothing on a device.

### The Jobs pages

- **Jobs:** plan work: which devices or tags, which updates, scripts before and
  after, now, once or on a schedule, a time window, retries, a restart if one
  is needed, and a roll-out (devices done in turns). A job's own page shows it
  running device by device. There you can read each step's output, run it
  again, copy it or delete it. It counts the runs that failed, are under way
  and are done, and you can narrow the list to any of those. For a roll-out it
  shows which devices are done, working or held back.
- **Policies:** make standing rules that install updates by themselves, see
  what each would install if it ran now, and approve the ones that ask first.
- **Scripts:** keep the scripts that jobs run before and after installing. A
  device runs them only if its agent was started to allow that.
- **Package checks:** see
  [When a package has to be checked after it changes](#when-a-package-has-to-be-checked-after-it-changes).

### The Tags page

A tag groups devices. You put some on by hand. Others a device gets by itself
from a rule, such as its operating system or having a security fix waiting. A
name with a colon, such as `site:berlin`, puts the tag in a group (here
`site`), and you can browse the page a group at a time and search it. Each tag
shows how many devices have it. A tag can also say how important its devices
are and give their security fixes
[deadlines](#deadlines-and-how-long-patching-takes) of their own.

### The Reports page

The portal can make a spreadsheet of a list every day, week or month, either
the whole list or one of your saved views, and keeps the newest few for you to
download. A report contains only what its owner is allowed to see. Tick "Send
me mail when it is made" to get a [mail](#mail) each time, saying that it was
made and how many lines it has, with a link to this page. The link asks you to
sign in. The spreadsheet is attached only if you tick that too (see
[Goals with a date](#goals-with-a-date), which you also set on this page).

### The Admin pages

- **Settings:** change how the portal behaves without restarting it, such as
  how long logs are kept and how much is written, how often agents scan, how
  long a sign-in and a token last, when an unused browser is signed out, when
  sign-ins pause after wrong passwords, and when a silent device is given up
  on. Each value is checked, shows its default and can be put back. There are
  three [cleanup rules](#cleaning-up-old-entries) too.
- **Sign-in providers:** see [Single sign-on](#single-sign-on).
- **Webhooks:** see [Webhooks](#webhooks).
- **Accounts:** give each person a name, an email address, a password and a
  role. Turn off the second factor of someone who lost it. End an account's
  connections to sign-in providers. Sign one person, or everybody, out of every
  browser.
- **Roles:** see [Accounts and roles](#accounts-and-roles).
- **Activity:** what was done and by whom, newest first, for as long as it is
  kept. Search by what was done, who did it and the day.
- **Logs:** the portal's own log and each device's, a day at a time. Filter by
  level, search a whole day for a piece of text, find a device's log by its
  name, and download it when something has gone wrong.

Settings, Sign-in providers, Accounts, Roles and Logs are for admins, or for a
role you gave that permission.

### Cleaning up old entries

Under **Settings** there are three rules. The page shows what the next daily
pass would remove or end before it does it.

- End the access of a device that has been silent for a long time. Off until
  you set it.
- Remove jobs that ran once, long ago. Off until you set it.
- Remove a device altogether 30 days after its access was ended, with its runs
  and the devices it looked after. This one is on. You can change the number of
  days or switch it off.

### Long lists and saved views

Devices, patches, vulnerabilities, the inventory, software, containers, tags,
end of support, a job's runs and the activity record are shown a page at a
time, with a note of which lines of how many you see. Narrow one by a search, a
tag or a filter and save that under a name. The saved view is then one click
away above that page, and is yours alone until you share it. Jobs, policies,
scripts, accounts and roles are listed whole.

### Your account

Click your name. Here you find everything that is yours:

- your display name, email address and picture;
- your saved views;
- how the portal looks to you: one of ten color themes drawn from the banner,
  each in a dark and a light version, and dark, light or the same as your
  device. This follows you to every browser;
- your password and second factor;
- every browser you are signed in on: which one, since when, from which
  address, through which provider, when it was last used and when it ends. Tick
  some and sign them out, or sign out all but this one.

The portal asks for your current password before you change your address,
password or second factor, connect your account to a sign-in provider, or sign
out your other browsers.

## Updating your machines

### What you can do from the portal

- **On a device's page:** check for updates now, tick updates and install
  them, install only the security fixes or everything, run a saved script,
  restart the device, set its tags and see the work it has done.
- **With a job:** do the same on many devices at once, now or later.
- **On the Patches page:** see every waiting update across all devices and who
  needs it.
- **On the Activity page:** see every change a person made, every job started
  and every result a device sent back.

Three things a device does only if its own agent was started to allow them,
whatever the portal asks:

| To allow | Start the agent with |
|---|---|
| Running saved scripts | `--allow-scripts` |
| Restarting the machine | `--allow-reboot` |
| Installing, uninstalling or rolling back software by name | `--allow-software` |

An agent that is not running as administrator cannot install system packages
and says so.

Every waiting update is marked with what installing it takes: **routine**
(nothing more), **restart** (the machine has to restart), **may need hands** (a
person may have to step in), or **restart, may need hands**.

### Making a job

A job has:

- a title;
- the devices and tags it applies to, and tags to leave out;
- which updates: security fixes only, everything, or names matching a pattern,
  of every kind of update source or of chosen ones (a kind is, for example,
  apt or winget);
- up to five actions before the updates and up to five after;
- when: now, once at a set time, or on a schedule.

A job can be disabled, started by hand, copied and deleted. Each run records,
for each device, what every step did, each update installed with its old and
new version, and the output of each script. Larger roll-outs, waiting times and
other fine control are in
[How a job goes about its devices](#how-a-job-goes-about-its-devices).

**Time window.** A job has a window. A device that has not started the work
inside it does not start at all.

**When something fails.** Choose whether to stop at the first failed step or
carry on, and how many times to retry failed updates. An update counts as
installed only if a fresh scan no longer lists it, whatever the installer said.

- If the installer reported a failure but the update is no longer listed, the
  agent looks at the machine and records installed or failed by what it finds
  there. It can do this with apt, dnf, yum, zypper, apk, containers and
  winget's PowerShell module.
- If nothing can tell, the update is recorded as **unconfirmed**. The job's
  page explains it, and the Dashboard counts it apart from installed and failed.
- A failed update says why: what was found on the machine, how the install
  ended, and the end of what the installer printed, including the package's own
  script.
- An installed update whose install script reported an error says so beside it.

**Roll-out.** A job reaches its devices all at once, one first and then the
rest, or one at a time, in order of name. The next devices get their turn only
when the ones before finished cleanly. Otherwise the roll-out stops and the
devices still waiting are skipped.

**Restarts.** Never, only if an update requires it, or always. For a machine
that runs virtual machines, see
[Restarting a machine with virtual machines on it](#restarting-a-machine-with-virtual-machines-on-it).

**Scripts.** You keep a library of saved scripts, for sh (Linux and others) or
PowerShell (Windows). A script that ends with exit status 0 has succeeded, 12
cancels the rest of the job on that device, and any other status is a failure.

### Asking for a second person

A setting, off until you set it, says on how many devices a job needs a second
person. Such a job waits, and the Jobs page and the job's own page say so,
until somebody approves it who did not make it, did not ask for this run and
has not changed a script it uses since.

- A job that one person made and another starts by hand has had two people.
- For a job on a schedule one approval stands until the job, or a script it
  runs, is changed. More devices getting its tags does not ask again.
- A run that nobody approves within the job's time window does not happen.
- An API key (see [The API](#the-api)) counts as the account it belongs to.
- The administrator token counts as a person of its own, so give it to somebody
  who does not run jobs.

### Tags made by rules

Besides the tags you put on by hand, a tag can have a rule. The rule can look at
the operating system, the processor, a name pattern, the kind of update source,
whether a security fix is waiting, whether anything is waiting, whether an
update of one of the four classes above is waiting, whether a restart is
needed, or whether nothing is waiting. A new portal starts with a set of these.
They are worked out again at each run, so a recurring job follows devices as
they change.

### Installing, uninstalling and rolling back software

A job can change software by name, as well as install updates. In the job form,
under "Before installing", choose what to do and where the software comes from,
and write one name to a line. For example, choose "Install", then `apt`, and
write `curl`, or `curl=8.5.0-2ubuntu10.6` for one particular version. On the
Software page, the buttons "Uninstall" and "Roll back" beside a package open the
same form with the package and its devices filled in. Nothing happens until you
save the job.

- The sources are `apt`, `dnf`, `yum`, `zypper`, `apk`, `pacman`, `opkg`,
  `pkg`, `snap`, `flatpak` and `winget`. `rpm` means whichever of dnf, zypper
  and yum the device has. `windows` means a program by the name Windows lists it
  under.
- Each device's agent must have been started with `--allow-software`. Otherwise
  the job says it was refused, and nothing changes. An agent too old to know
  these steps refuses them too.
- Whether it worked is read from a fresh list of what is installed, not from
  what the tool said.
- A package that other packages need is not uninstalled. The job's result names
  the ones that need it.
- A job never touches a kernel, the package manager, the base of the system or
  patchbreech itself.
- Rolling back without giving a version goes to the version before, with apt,
  dnf, yum, pacman (from the files it kept), snap and flatpak. With zypper, apk
  and winget you have to name the version, and the source must still have it.
  pkg (FreeBSD) and opkg (OpenWrt) cannot be rolled back.
- A policy installs the newer version again after a rollback. To keep the
  earlier one, [hold the name](#what-is-never-to-be-installed).
- A job like this needs the permission "Installing updates", and on many devices
  it waits for a second person like any other job.

### How a job goes about its devices

Everything here is folded away on the job and policy forms. Left empty, a job
behaves as described in [Making a job](#making-a-job).

**Larger steps.** Choose "one device first" under "Across the devices", then say
how many devices go first, what percent of the devices goes in each step after
that, and how many minutes to wait between steps. For example 5 first, then 10
percent at a time, with 60 minutes between. A step that does not finish cleanly
on every device stops the roll-out.

**Following another job.** Open the job that is to go first and choose "Make a
job that follows this one". The new job starts, at or after its own time, once
the earlier job's latest run has finished and at least the percent you give
(all of them unless you say) succeeded. If fewer did, that start is skipped and
the activity record says why. Starting the job by hand does not wait.

**Devices that join later or come back.** Give a date under "Also take in
devices that join later or come back". Until then a device that newly fits the
job's tags gets the job's work, and a device that was away when its turn came
gets it when its agent asks again. A roll-out that has stopped takes in nobody
new. Disabling the job stops this.

**Spread start times.** Each device gets its own start time inside the window,
the same place every time, so that they do not all download at once.

**Downloading ahead.** Give a number of hours. A device that will run the job
within that time downloads the packages first and installs nothing. This works
for apt, dnf, yum, zypper, pacman, pkg and opkg.

**Warning before a restart.** Give the minutes of warning and, if you like, how
often the person may put the restart off by an hour. A person signed in to
Windows sees a message box. On a Linux desktop they get a notification with
buttons. A person at a Linux terminal is told with `wall` and cannot put it off.
With nobody signed in the device restarts at once. FreeBSD and macOS give no
warning yet.

**A limit.** "Install at most this many updates" leaves the rest for the next
run, security fixes first. Arch Linux upgrades everything or nothing, so there a
run with more waiting than the limit installs none.

**Your own programs.** Start the agent with `--run-before` and `--run-after`,
each with the full path of a program on that machine (the environment variables
are `PATCHBREECH_RUN_BEFORE` and `PATCHBREECH_RUN_AFTER`), for example to stop
a service before patching and start it again afterward. Both need
`--allow-scripts`. If the first one fails the job runs nothing. The second one
runs either way.

### Being told when a job starts and when it ends

A job or a policy can say who is told of it: accounts, which get mail, and
[webhooks](#webhooks), which are called. Choose them in the last box of the new
job form, or later on the job's page under **Told when it starts and ends**,
**Change**. In the setup file and the API they are `tell_by_mail`, a list of
account names, and `tell_webhooks`, a list of webhook names.

The message when a run starts says what runs and on how many devices. The one
when it ends says how many succeeded, how many failed and how many never
answered, and links to the job. For example:

```
Policy "Security, nightly" finished on 40 devices: 38 succeeded, 1 failed, 1 never answered.
```

A device that never answered did not collect the work within its window, or took
it and never reported back. Mail needs a mail server on the Settings page (see
[Mail](#mail)), and the account needs an email address and permission to see
jobs. A message that the mail server does not take is tried again, later each
time, for a day, and the job's page says why. A webhook that is also told of
every job gets one call, not two.

### Co-owners of one job

On the same page, or in `co_owners`, name the accounts that co-own a job or a
policy. A co-owner may run it, approve or skip a run that waits, turn it on and
off, and cancel its waiting runs, without having the permission to do that to
every job. It gives nothing else: running or approving a job that installs
updates still needs the permission to install updates, and a second person's
approval is still asked for where it applies. Only somebody with the permission
for jobs can name co-owners, and copying or deleting a job also needs that
permission. An API key needs that permission too, also for a co-owner.

### Restarting a machine with virtual machines on it

VMware Workstation does not shut its virtual machines down when the machine
restarts: they lose power, along with whatever they were writing. So before a
job restarts such a machine, the agent shuts each running one down from inside
and waits up to fifteen minutes. If one stays up, the machine is not restarted,
the ones that had stopped are started again, and the job says which it was. The
same is done for the virtual machines of VirtualBox, and for those that libvirt
runs on Linux. Hyper-V and Proxmox VE handle their own.

After the restart the agent starts the ones it had stopped, and no others. On
Windows it waits until the machine has been up for five minutes with no update
being worked on. Windows can restart a second time by itself to finish an
update, and a virtual machine that was starting by then would lose its power.
Until then the virtual machines are also kept from starting with the machine.
If the updates ask for another restart, it is made during that time.

When a job or a policy covers both a machine and virtual machines on it, and
restarts, they share one restart:

- The virtual machines install their updates first and are not restarted.
- Then the machine they run on installs its own, and is restarted once if it or
  one of them needs it.
- If one of them does not finish cleanly, the machine still installs its updates
  and is not restarted. The activity record says so.

The portal knows what runs where by the addresses of the network cards, and a
device's page shows it. A job whose order of tags puts the machine before its
virtual machines keeps that order, and each is then restarted by itself.

The portal may itself run on one of them. The job's result is then kept and
delivered when the portal is back. To shut a VMware virtual machine down from
inside, VMware Tools have to be running in it. A VirtualBox one is told by its
power button, so its system has to be set to shut down for that, and it is
started again without a window.

## Finding what is not being updated

### When updating stops

Updating can stop without anything failing: a machine goes quiet, a package
source stops answering, an update waits for weeks because nothing that runs
takes it, a policy is left covering no device. The Dashboard counts each of
these, and each count leads to the devices or policies concerned:

- devices that have **stopped reporting**;
- devices that **could not check everything**, with the reason on each device's
  page;
- devices **where an update has waited 30 days or longer**, whatever the reason
  (no policy covers the device, the update is held back, or what should install
  it has stopped). The number of days is a setting, and 0 switches the count
  off;
- **policies that are not doing their work**: one that covers no device, one
  whose run was not approved in time, one whose last run no device took. The
  Policies page says which it is.

To be told by mail, tick "Tell me by mail when updating stops somewhere" on your
account page. Your account needs an email address and a role that may see the
devices. The portal looks every ten minutes and sends one message when
something new needs attention, with what is new, where to see it and how things
stand in all. It never sends one message for each device, and does not repeat
what it already told you. So that a laptop switched off overnight is not news,
mail about a silent device waits until it has been silent for 24 hours, and mail
about a kind of update that cannot be checked waits 24 hours too. Both are
settings, under Watching. A message that could not be sent is tried again at the
next look, and your account page says why it could not.

### What nothing installs

A policy installs what it chooses on the devices it covers, and says nothing
about the rest. That is where updates are forgotten: a machine never put under a
policy, a program from its publisher's own repository on a machine whose policy
installs security fixes only, a kernel on a machine whose policy leaves out
whatever needs a restart, a held package, a container pinned to one exact image
(by digest).

The **Not covered** page, under Patches, lists all of them. An update is covered
when a policy that is switched on covers its device and would choose it.
Everything else is on the page with one of these reasons:

| Reason | What it means |
|---|---|
| **On a device no policy covers** | No switched-on policy applies to the device. |
| **Taken by no policy on its device** | The device has policies, and each leaves this update out. |
| **Cannot be installed automatically** | The machine says it is held back, pinned, or started from an image that names no tag. |
| **Known to no package manager** | A program somebody put on the machine by hand (not an update). |

For the second reason, the device's own page says why beside the update, one
sentence for each policy, such as "Nightly: it installs security fixes only, and
this is not marked as one".

**Programs put there by hand.** A scan looks at what is in `/usr/local/bin`,
`/usr/local/sbin` and `/opt` and asks the machine's package manager who owns
each. What nobody owns is reported as software of the kind `file`, by its path,
with the day it was last changed. Nothing can tell whether a newer one exists,
which is why it is listed. A link to a file that a package owns belongs to that
package and is not listed. In `/opt` a folder is one line. Nothing is looked
for inside a container: what an image holds is the image's, and a container's
list is its packages.

On Windows such a program is one installed for the whole machine that winget
could not match to any of its sources. It is listed by the name Windows shows,
as software of the kind `windows`. When winget could not search a source, or
its listing names no source at all, nothing is marked, because then every
program would look unknown. A program installed for one person is looked at as
that person, signed in or not, and the page says whose it is. A program from the
Microsoft Store is compared with the Store's own catalog (`msstore`).

Finding hand-installed programs has been tested on Debian, Ubuntu, Alpine,
Fedora, Rocky Linux, Amazon Linux 2, openSUSE Leap, Arch Linux, OpenWrt and
FreeBSD 15.0.

A line on the page is one update of one version with one reason, with how long
it has been waiting and on how many devices. An update a policy will install
after the number of days it waits, or once somebody approves the policy's run,
counts as covered. The Dashboard counts the devices that have something on the
page, and shows nothing when there are none. A program put there by hand is on
nearly every machine and does not count.

The page lists what is waiting, so it is only as complete as the scans. A kind
of update that a device could not check is not on it, and that device is counted
as one that could not check everything. You can filter the page by reason,
search it by name and download it.

### When a package has to be checked after it changes

Some updates install cleanly and break something anyway: one that replaces a
program you had put a newer version of in its place, or that brings back its own
settings. A **package check**, under Jobs, is for those.

You name a package, or a pattern for names, and a saved script that ends with
exit status 0 when all is as it should be. The script runs on a device each time
that package has become another version there, whatever changed it: a job, a
policy, the system's own updates or a person at the machine. The portal sees
this in the software the device reports, so a change made outside patchbreech is
checked after the device's next scan.

A second script can repair what does not hold. It runs when the first one fails,
and then the first one runs again. The Package checks page says where each check
holds, was repaired or does not hold, and the device's page shows what the
scripts said. Whoever asked to be told by mail when updating needs attention is
told of a check that does not hold. The agent has to have been started with
`--allow-scripts`.

### What is never to be installed

A policy has names of its own that it never installs. The **Held** page, under
Patches, is for a name that nothing is to install: no policy, no job and no
button. Give a name or a pattern such as `linux-image-*`, and hold it on every
device, on the devices with one tag, or on one device, with a word on why if you
like. Give it a day to look at it again, and from that day on the Dashboard asks
you to. Nothing is released by itself.

A name can also be held to the version of something else. For example, an agent
that must not be newer than the server it reports to is held to that server's
package, or its container, on the device that runs it. The update is then
installed as far as the version over there and no further, and is released by
itself once that device reports a newer one. Only the numbers of the two
versions are compared, and what cannot be compared is held. To have the server
updated first in the same run, give the job or the policy an order: tags, first
to last.

A held update stays in the device's list and on the Not covered page, with the
reason beside it, and is not counted as one that can be installed. It is also
kept from coming in with something else. A hold takes effect at once, for work
queued before it too, and lasts until somebody deletes it. It cannot use a tag
that a device has because of what is waiting there, since a hold changes that,
and a tag that a hold uses cannot be deleted before the hold. A hold does not
stop a person at the machine, or a script you have a job run.

## Other software and devices

### The agent's own program

A portal started with `--programs` hands out the program for each system, and an
agent asks with each scan whether that one is newer than itself. If it is, the
device has one more waiting update, of the kind `patchbreech`, and a job or a
policy installs it like any other. So update the portal first, and its agents
follow by the same tags, windows and roll-outs.

The new version has to be signed by patchbreech's makers (or by a key you name
with `--update-keys`; see [INSTALL.md](INSTALL.md), "Signed updates"). What was
downloaded also has to match the portal's checksum, run on the machine and
report the version it was offered as, before it takes the old program's place.
The agent finishes its job and hands over the result, and then carries on as the
new program. If the new one has not reached the portal within ten minutes, or
was started three times without reaching it, the old program comes back, and the
update is held back for a day with that reason. An agent installed from a
package is left to its package. A Windows service is started again within a
minute. Elsewhere the agent does not stop.

### Software that runs from a Git checkout

On the machine itself, an administrator tells Git which checkouts are kept up to
date, and what runs once the files are new:

```sh
git config --system patchbreech./opt/app.follow main
git config --system patchbreech./opt/app.after 'systemctl restart app'
```

`follow` is a branch, or a line of version tags as for a container: `1.2` goes
from v1.2.0 to v1.2.3 and not to v1.3.0, and `any` takes every newer version. A
branch whose name looks like a version is written `branch:1.2`. The remote is
the one called `origin`.

A scan asks the remote and writes nothing. An update only ever goes forward: a
checkout with changes that are in no commit, or with commits its branch does not
have, is left as it is and listed with that reason. If what runs afterward
fails, the checkout goes back to where it was and it runs again. Git runs as the
account that owns the folder, without the repository's own hooks.

### Programs from their maker's release page

A tool in `/usr/local/bin`, or a Windows installer that winget does not know,
has nothing that says where its next version comes from. On the **Vendor
releases** page, under Patches, you say it, once for each program:

- where the program is, and what makes it print its version;
- where the newest version is named: a repository on GitHub, whose newest
  release counts, or a web address whose answer contains the version. You can
  keep it on one line, such as 1.36. Where one repository releases several
  programs, you say how this one's tags begin, such as `cli-v`;
- what the file is called, with `{version}` and the machine's processor type
  filled in, and which file inside is the program if it is an archive (`.zip`,
  `.tar.gz` or `.tar.bz2`). A program that is only compressed (`tool.gz`,
  `tool.bz2`) is unpacked as it is;
- how the file is checked: by the checksum its maker published (SHA-256 or
  SHA-512), by a signature made with the maker's key, or on Windows by who
  signed it. Nothing is installed that cannot be checked;
- whether it is an installer that is run, or the program itself. An installer
  inside an archive is run with everything beside it there, and a `.msi` is
  given to Windows Installer. If it ends with the status that says a restart
  completes it, the update counts as installed and waits for that restart. The
  two such statuses of Windows Installer are known, and you can name another;
- what runs once it is in place, such as a restart of its service, and what
  proves that it works.

**Checksum or signature?** A checksum shows that the file arrived whole, but
whoever can change a release page can change the checksum on it too. A
signature shows who made the file, as long as you got the key from somewhere
else. Keys of minisign, keys in PEM format (what cosign and openssl use) and
GnuPG keys are read. GnuPG keys need GnuPG on the machine, which Debian and
Ubuntu call `gpgv`. A signature of the list of checksums, such as
`checksums.txt.sig` beside `checksums.txt`, is checked against that list, and
the file against the checksum in it.

**Sigstore.** Many makers sign without a key of their own, through Sigstore, and
publish a file ending in `.sigstore.json`. It names who signed, mostly the
GitHub workflow that built the release. In place of a key, write the word
`sigstore` and that name, such as
`sigstore https://github.com/example/tool/.github/workflows/release.yml@refs/tags/*`,
where a star stands for the tag. For a signer that is not a GitHub workflow,
the address of who vouches for it comes third. The agent checks the signature,
that Sigstore's authority issued the certificate, that both are in Sigstore's
public logs, and the name, without asking anybody. Sigstore's own keys are part
of the program, so when Sigstore changes them you need a newer patchbreech to
check what was signed afterward. Where a maker publishes no checksum at all, the
word `github` uses the one GitHub keeps for each file of a release.

**Ready-made definitions.** Twenty-two are ready, and the form can start from
one: age, the AWS CLI, the Bitwarden CLI, cloudflared, the GitHub CLI,
gitleaks, helm, k3s, k9s, kubectl, node_exporter, rclone, restic, runc, sops,
Trivy, Velociraptor and yq, all for Linux, and four for the driver of NVIDIA's
GeForce cards on Windows: for a desktop or a laptop, and for the cards NVIDIA
still develops the driver for or the older ones. Look one over before you save
it: only you know where the program is on your machines and what has to be
restarted afterward. Give the driver a tag of the machines it is for. The screen
can go dark for a moment while it is installed.

New versions are then listed as updates of the kind `vendor-release`, and the
same jobs and policies install them. The old program is kept until the new one
has reported its version and the proof has succeeded, and is put back if either
fails. An installer cannot be undone this way. A program that is defined is no
longer on the Not covered page.

An agent runs what a definition names, so it takes definitions only when it was
started with `--allow-scripts`, and only an account that may run scripts can
make them.

### Devices that cannot run an agent

A router, a switch or an appliance can be looked after by an agent on another
machine, which signs in to it over SSH (remote login) the way an administrator
would. Give that agent a targets file:

```json
[
  {"name": "edge-router", "ssh": "root@192.0.2.1", "key": "/etc/patchbreech/router.key"},
  {"name": "backup-box", "ssh": "admin@192.0.2.20", "sudo": true, "allow_reboot": true}
]
```

```sh
patchbreech agent --targets /etc/patchbreech/targets.json
```

Each target appears in the portal as a device of its own, marked with the agent
that looks after it, with its own waiting updates, tags, jobs and history.
Checking, installing and running scripts work as on any device: the agent gets
the work and carries it out on the target. The agent finds the updates of the
target's own package manager and base system, and on OpenWrt, OPNsense, pfSense
and TrueNAS those of the whole system. snap, flatpak and containers need an agent
on the machine itself. After a job on a target only that target is scanned again;
all of them are scanned as often as the agent's own machine.

| Field | Meaning |
|---|---|
| `name` | What the portal calls the device. |
| `ssh` | Where to sign in, as `user@host`. |
| `port` | SSH port, if not 22. |
| `key` | Private key file. Without it, the account's default key is used. |
| `sudo` | Run commands through `sudo -n`, for a login that is not root. |
| `allow_reboot` | Let the portal restart this device. The agent must also have been started with `--allow-reboot`. |

The login stays in that file on that agent. The portal is never told how a
target is reached. A target has no secret of its own, so it cannot talk to the
portal. Only its agent can speak for it.

### Devices that are only reported on

For some devices patchbreech can ask what they run but installs nothing: network
switches and routers, storage servers, virtualization hosts, old Unix machines,
and Windows machines on which you do not want an agent. For each, the portal
shows the maker's system and version, and what is newer where that can be found
out. Where it cannot, the device's page says so in one sentence. A device is
not shown as up to date just because nothing newer was found. No scripts run on these devices and they are
not restarted. A job that would install something
on one reports it as held back.

This was built from the makers' documentation and has not been tried on a real
device of any of these kinds.

**Over SSH.** Add `type` to a target:

```json
[
  {"name": "core-switch", "type": "ios", "ssh": "readonly@192.0.2.10", "key": "/etc/patchbreech/switch.key"},
  {"name": "host1", "type": "esxi", "ssh": "root@192.0.2.11", "key": "/etc/patchbreech/esxi.key",
   "depot": "/vmfs/volumes/store1/update.zip", "profile": "ESXi-8.0U3b-standard"}
]
```

| `type` | Device | What is newer |
|---|---|---|
| `routeros` | MikroTik RouterOS | The router runs its own "check for updates", which asks MikroTik. |
| `esxi` | VMware ESXi | With `depot` and `profile`, what that image profile would install, from a dry run of `esxcli` that changes nothing. Without them, not known. |
| `ios` | Cisco IOS and IOS XE | Not known: Cisco tells only registered accounts. |
| `junos` | Juniper Junos | Not known: Juniper's releases need a signed-in account. |
| `fortios` | Fortinet FortiOS | Not known: Fortinet's releases need a signed-in account. |
| `dsm` | Synology DSM | Not known: there is no list a program can read. |
| `qts` | QNAP QTS | Not known: there is no list a program can read. |
| `unraid` | Unraid | Not known: patchbreech reads no list of releases. |
| `aix` | IBM AIX | Not known: patchbreech does not ask IBM's Fix Central. |
| `hpux` | HP-UX | Not known: HPE's patches need a support contract. |

**Over SNMP** (a way of asking network devices about themselves), for a device
you do not want to give a login to. It shows what the device calls itself (its
description and system name) and nothing about newer releases. Use version 3:

```json
[{"name": "printer1", "snmp": "192.0.2.30", "user": "reader",
  "password_file": "/etc/patchbreech/snmp.password", "privacy_file": "/etc/patchbreech/snmp.privacy"}]
```

`auth` is `sha256` (the default), `sha512` or `sha1`. With `privacy_file` the
exchange is encrypted with AES-128. Without it, it is signed but can be read on
the network. MD5 and DES are not supported.

A device that only has version 2c needs `"snmp_version": "2c"` and
`"community_file"`. **Warning:** version 2c sends the community, which is its
only password, across the network as plain text, and nothing proves that an
answer came from the device. Use it only on a network you trust, with a
community that can read and not write.

**Over WinRM** (Windows remote management), for a Windows machine without an
agent. patchbreech reads what it is, what is installed and what Windows Update
has waiting. It installs nothing: Windows does not let updates be installed over
a remote sign-in.

```json
[{"name": "host1", "winrm": "host1.example.com", "user": "patchreader",
  "password_file": "/etc/patchbreech/host1.password", "ca": "/etc/patchbreech/company-ca.pem"}]
```

- The machine needs a WinRM listener for HTTPS (port 5986). Plain HTTP is never
  used, and the certificate is always checked. `ca` names the certificate of
  whoever issued it, when your system does not already trust it.
- Sign in with a local account and its password, which needs Basic
  authentication turned on in the machine's WinRM service
  (`winrm set winrm/config/service/auth @{Basic="true"}`), or with a client
  certificate (`cert` and `key` in place of `user` and `password_file`), which
  needs certificate authentication turned on and a mapping to a local account.
  NTLM and Kerberos are not supported, so domain accounts cannot be used.
- The account has to be an administrator of the machine.
- The machine needs PowerShell 3.0 or newer.

These fields are for devices that are only reported on:

| Field | Meaning |
|---|---|
| `type` | What kind of device an `ssh` target is, from the table above. |
| `depot`, `profile` | For `esxi`: where the update depot is and which image profile to compare with. |
| `snmp`, `winrm` | The address to ask, in place of `ssh`. `port` changes the port (161 and 5986). |
| `user` | The account for SNMP version 3 or for WinRM. |
| `password_file`, `privacy_file`, `community_file` | Files that hold the secrets. A secret is never written in the targets file itself. |
| `auth`, `snmp_version` | See SNMP above. |
| `cert`, `key`, `ca` | For WinRM: the client certificate and its key, and the certificate of the server's issuer. |

**Old Windows.** The agent does not run on Windows 7, Windows 8.1 or Windows
Server 2012 R2 and older: it is built with Go, which needs Windows 10 or Windows
Server 2016 or newer. Reporting over WinRM, above, is the way to see them, with
PowerShell 3.0 or newer installed (Windows 7 comes with 2.0). This has not been
tried.

### Phones, tablets and Chromebooks

A company usually manages its phones, tablets and Chromebooks through a
service. patchbreech can ask that service which devices there are and shows
them beside your other devices: which version each one runs, whether a newer
one is out for it where that can be said, and until when a Chromebook still gets
updates. It installs nothing on them and changes nothing at the service. It
signs in with permissions that only allow reading.

Two services can be asked: Microsoft Intune and Google Workspace. You add one
entry for each to the targets file of an agent, the same file as in "Devices
that cannot run an agent". The agent needs to reach the service and, for the
newest versions, `gdmf.apple.com`, `source.android.com` and
`versionhistory.googleapis.com` over HTTPS.

**Microsoft Intune.**

1. In the Microsoft Entra admin center, go to Identity, Applications, App
   registrations and select New registration. Give it a name such as
   patchbreech and select Register. Note the Application (client) ID and the
   Directory (tenant) ID shown on its Overview page.
2. Select API permissions, then Add a permission, Microsoft Graph, Application
   permissions. Tick `DeviceManagementManagedDevices.Read.All` and select Add
   permissions.
3. Select Grant admin consent. An administrator has to do this; without it the
   service refuses the list.
4. Select Certificates & secrets, Client secrets, New client secret. Copy the
   secret's value into a file on the agent's machine that only the agent can
   read, for example `/etc/patchbreech/intune.secret`. The secret expires on
   the date you chose; make a new one before then.

```json
[
  {"name": "company phones", "intune": "00000000-0000-0000-0000-000000000000",
   "client_id": "00000000-0000-0000-0000-000000000000",
   "client_secret_file": "/etc/patchbreech/intune.secret"}
]
```

Only phones, tablets and Chromebooks are taken. Add `"computers": true` to show
the Windows PCs and Macs that Intune manages too. For them patchbreech shows the
version and does not work out whether a newer one is out; install the agent on a
computer to see that. For a national cloud add `login_url` and `graph_url`, for
example `https://login.microsoftonline.us` and `https://graph.microsoft.us`.

**Google Workspace.**

1. In the Google Cloud console, select or create a project and turn on the
   Admin SDK API.
2. Under IAM & Admin, Service accounts, select Create service account. Open the
   account, go to Keys, Add key, Create new key, choose JSON and select Create.
   Copy the downloaded file to the agent's machine, for example
   `/etc/patchbreech/workspace.json`, readable by the agent only.
3. On the same account, show the advanced settings and copy the Client ID.
4. In the Google Admin console, as a super administrator, go to Menu, Security,
   Access and data control, API controls, Manage Domain Wide Delegation, and
   select Add new. Enter the Client ID and these two scopes, then select
   Authorize:
   `https://www.googleapis.com/auth/admin.directory.device.chromeos.readonly,https://www.googleapis.com/auth/admin.directory.device.mobile.readonly`

```json
[
  {"name": "workspace devices", "google": "admin@example.com",
   "key_file": "/etc/patchbreech/workspace.json"}
]
```

`google` is the address of an administrator who may see the devices; the
service account acts as that person. Google says a new delegation can take up to
24 hours to work.

**What you see.** The entry itself appears as one device. If the service cannot
be read, the reason is written on its page. Every phone, tablet and Chromebook it
lists appears as a device of its own, known by the service's own ID, so a renamed
phone stays the same device. A device that the service no longer lists stops
reporting. The date of its last contact with the service is in its software list.
The service is asked at most once every ten minutes.

**What "newer" means here.**

- **iPhone and iPad.** Apple publishes which versions it offers for which model.
  Where the service names the model the way Apple's list does (such as
  `iPhone14,7`), the answer is for that model. Otherwise an update is shown only
  when every model has a newer release of the same major version, for example
  iOS 18.6 when every model on version 18 is offered 18.7 or later. In other
  cases the device's page says what Apple's newest version is.
- **Android.** The page says how old the security patch level is, for example
  "3 months old", compared with Google's newest Android security bulletin.
  Whether an update is out only the phone's maker knows. Google Workspace does
  not document the form of its patch level, so there it is read only when it is
  a date.
- **Chromebooks.** The version is compared with the newest ChromeOS in the
  stable channel. Google releases it in stages, and a device on the long-term
  support channel stays on an older one on purpose. The Support page shows the
  date Google stops updating the device.

One agent takes up to 50,000 devices from these services. If there are more, the
entry's own page says that the rest are not shown.

### Machines with no direct way out

A **gateway** is a proxy (a go-between) through which such machines reach the
portal and their package repositories. It also keeps every package file it
fetches over plain HTTP, so a hundred machines installing the same update
download it once.

```sh
# On a machine that can reach both the internet and the others:
patchbreech gateway --listen 0.0.0.0:8481 --cache /var/cache/patchbreech \
  --clients 192.0.2.0/24 --portal https://portal.example

# On each machine behind it:
patchbreech agent --portal https://portal.example --proxy http://gateway.example:8481
```

| Gateway flag | Variable | Meaning |
|---|---|---|
| `--listen` | `LISTEN` | Address to listen on. Default `127.0.0.1:8481`, this machine only. |
| `--cache` | `CACHE` | Folder for the kept package files. |
| `--cache-size` | `CACHE_SIZE` | Most the cache may hold, in gigabytes. Default 20. The least recently used files go first. |
| `--clients` | `CLIENTS` | Networks whose machines may use the gateway. Default: this machine and the private ranges. |
| `--allow` | `ALLOW` | Destination domains to allow, separated by commas. Empty allows any public destination. |
| `--registries` | `REGISTRIES` | Container registries to mirror. Default `docker.io`, `ghcr.io`, `quay.io`, `registry.k8s.io`, `mcr.microsoft.com`, `gcr.io`; `none` turns the mirror off. |
| `--portal` | `PORTAL` | Address of the portal, the one private address the gateway will connect to. |

The variables are written without their prefix: `LISTEN` is
`PATCHBREECH_LISTEN`. The gateway also takes `--log-server` (see
[The log on another system](#the-log-on-another-system)).

`GET /status` on the gateway's own address returns its counts as JSON: requests
served from the cache, files fetched and kept, bytes saved, tunnels, refusals
and the size of the cache, and the same for the registry mirror under names
starting `mirror_`.

**Container images.** The gateway is also a mirror for container registries:
the first machine to pull an image fetches its layers through the gateway, and
every machine after it gets them from the gateway.

On Linux, an agent can set this up for you. Start it with
`--proxy http://gateway.example:8481 --engine-gateway`, or set
`PATCHBREECH_ENGINE_GATEWAY=true`. Docker and Podman on that machine then fetch
images of Docker Hub through the gateway, and containerd, as Kubernetes uses it,
fetches from every registry the gateway mirrors.

- Docker takes the new setting without a restart, so your containers keep running.
- If the gateway's address begins with `http://`, the agent also lists it under
  Docker's `insecure-registries`, because Docker asks for that.
- Settings you made yourself stay as they are.
- containerd is set up only when `config_path` is set in
  `/etc/containerd/config.toml`.
- What the agent added is taken away again when you leave the option out, change
  the gateway's address or uninstall the agent.
- The agent's log says in one line what it did, or why it did nothing.

This has not been tried with a real engine yet.

To set it up by hand, add `http://gateway.example:8481` to Docker's
`registry-mirrors` (Docker mirrors Docker Hub only), or give containerd a
`hosts.toml` for each registry that names the gateway with
`capabilities = ["pull", "resolve"]`.

How the gateway treats images:

- Every layer and manifest is kept by its digest (its fingerprint) and checked
  against it before it is kept and again before it is served.
- A tag is still checked with the registry on every pull. It comes from the cache
  only when the registry says it is unchanged or does not answer, and the log
  says which.
- A pull that carries a login of its own is passed through and never kept.
- With `--allow`, list the registries' download hosts too.
- This has been tested with Docker Hub and registry.k8s.io. The other registries
  on the default list, and private images, have not been tried.

What the gateway keeps and refuses:

- **Kept:** package files fetched over plain HTTP (`.deb`, `.rpm`, `.apk`,
  `.ipk`, `.msu`, `.cab`, `.msi` and their relatives). A published package never
  changes, and the package manager checks each one against a signed list (the
  index), so a kept copy cannot be passed off as something else.
- **Never kept:** indexes and release files, which change under the same name,
  and anything fetched through an HTTPS tunnel, which the gateway carries
  untouched and cannot read.
- **Repositories that are HTTPS only:** give the machine the repository's address
  on the gateway instead, `http://gateway.example:8481/mirror/` followed by the
  repository's host and path. The gateway fetches it over HTTPS itself, checking
  the certificate, and keeps the package files. For apt that is a line such as
  `deb http://gateway.example:8481/mirror/download.example.org/linux/debian stable main`.
  The machine still checks every package against the repository's signed index,
  so the gateway is not trusted for what the packages contain. A request that
  carries a login is passed on and never kept.
- **Refused:** private, loopback and link-local destinations, so the gateway is
  no way into the network it sits on; tunnels to any port but 443; and any client
  outside `--clients`. A name is checked against the very address that is then
  connected to.
- **A portal behind a shared reverse proxy:** the portal's address is the one
  private destination allowed, and a reverse proxy may serve other sites from it.
  So a tunnel to that address is carried only if the connection's first message
  asks for the portal by name. Any other site, and anything that is not an
  encrypted connection, is cut off.

**What uses the gateway.** The agent's own traffic to the portal, its registry
checks, apt, and winget on Windows. Container images are pulled by the container
engine: see `--engine-gateway` above. Windows Update uses the system's own proxy
setting, so point that at the gateway separately. Devices without an agent fetch from wherever they
already do.

**On Windows.** The agent gives winget the gateway as winget's own `--proxy`
argument, for the machine's programs and for each person's. winget takes that
argument only where it is allowed, so an agent with a gateway allows it for the
machine as it starts, through Microsoft's policy
`EnableWindowsPackageManagerProxyCommandLineOptions`, and takes that back when it
has no gateway any more or is uninstalled. The policy sends nobody's own winget
anywhere else. If your own policies already say yes or no to it, that stays.
With a no, winget goes out directly and the agent's log says so once. The agent
also hands Windows Update the gateway, to no effect: Windows 10, Windows Server
2016 and later ignore a proxy handed to an update session, as Microsoft
documents, so set the machine's own proxy to the gateway. The log says that once
too.

## Accounts and signing in

### Accounts and roles

The administrator token signs in as an admin and is how the first accounts are
made, under **Accounts**. After that each person signs in with their own name and
password, and the activity record says what each one did. A **role** says what
an account may do.

| Built-in role | May |
|---|---|
| viewer | Read everything but the logs, the settings and the accounts. |
| operator | Also send work to devices: check, install, run a saved script, restart, and make jobs and tags. |
| admin | Also write and delete scripts, add devices and end their access, read the logs, and manage settings, accounts and roles. |

Those three cannot be changed. Under **Roles** an administrator can make others.
A role is a name, a description and a level (no access, read, or read and write)
in each of seventeen areas:

- ten that an API key also has: devices, installing, restarting, running saved
  scripts, jobs and policies, the inventory, vulnerabilities, tags, the activity
  record and the overview;
- seven that only people have: reports, writing scripts, adding devices and
  ending their access, the logs, settings, accounts and roles, and making API
  keys of one's own.

A page shows only what its reader may use, and a form offers only what their
role holds, saying in one line what was left out. Nobody can make or change a
role, or give an account one, that holds more than their own. Deleting a role
that accounts have asks, in the same step, which role they get instead. No
change can leave the portal without an account able to manage accounts and
roles, and the administrator token remains a way in. A change to a role takes
effect at each person's next request, and their API keys lose what the role lost
at once.

Writing scripts is for admins because a script runs as root (the all-powerful
account) on any device that allows scripts. An operator can run the ones an
admin has saved. The role is checked on every request, so changing a role, or
turning an account off, takes effect at once and signs the account out. Nobody
can take away the rights of the account they are signed in with.

**Passwords** are at least 12 characters and are stored only as a salted PBKDF2
(HMAC-SHA256, 600,000 rounds) hash, a scrambled form that cannot be turned back.
The account's name and address, the word patchbreech and the words your
organization lists under **Settings**, Signing in, do not count toward the 12,
because someone guessing tries them first.

**A second factor** is a six-digit code that changes with time, from any
authenticator app, asked for along with the password. Each account can add one
under **Your account**, and Settings can require it of every account. A code is
accepted once. An admin can turn an account's second factor off if its phone is
lost. Keep the administrator token somewhere safe for the day no account can
sign in.

### Single sign-on

People can sign in through your organization's **identity providers** (the
services where they already sign in, such as Okta or Microsoft Entra ID)
instead of typing a password here. A portal can have several, each using one of
two standards, OpenID Connect or SAML 2.0, and each is one more button on the
sign-in page. You add them on **Sign-in providers**, under Admin. That page says
whether each provider can be used and gives the exact addresses to hand to it.

**OpenID Connect** takes three steps:

1. **At the provider**, register the portal as a web application that signs
   people in with an authorization code. Its sign-in redirect address is the
   portal's address followed by `/login/sso/<ID>/back`, where the ID is the
   short name you will give the provider here, such as
   `https://patchbreech.example.org/login/sso/okta/back`. The provider gives you
   a client ID and a client secret.
2. **On the portal's machine**, put the client secret in a file of its own, in a
   folder only the portal can read, and start the portal with `--sso-secrets`
   naming that folder. The file is read at each sign-in and the secret is kept
   nowhere else, so a new secret needs no restart.
3. **On Sign-in providers**, add the provider: its ID, the name for its button,
   its issuer address exactly as the provider shows it, the client ID, and the
   name of the file that holds the secret.

**SAML 2.0** takes two steps:

1. **At the provider**, add the portal as a SAML application. Its single sign-on
   address (the assertion consumer service) is the portal's address followed by
   `/login/sso/<ID>/acs`. Its audience (entity ID) is the portal's address
   followed by `/login/sso/<ID>/metadata`, which also serves the portal's own
   metadata for a provider that reads it. Set the name ID format to Persistent,
   with a value that never changes for a person, and have the assertion signed
   with RSA-SHA256.
2. **On Sign-in providers**, add the provider with the address of its metadata.
   The portal reads the provider's name, sign-on address and signing keys from
   there, and reads it again when the provider changes its key. A SAML provider
   needs no secret.

**Connecting your account.** Each person does this once: sign in with your
password, open **Your account** and press **Connect** beside the provider, which
takes you there and back. From then on that provider's button signs you in. An
account is tied to the provider's own lasting identifier for the person (the
`sub` of an ID token, or the persistent name of a SAML assertion) and never to
an email address, because a provider does not promise that an address is the
person's own or stays theirs. That is why nobody is connected automatically. An
account can be connected to several providers.

**What the portal checks.** For OpenID Connect: the ID token's signature against
the provider's published keys (RS256, ES256 or ES384, whichever the key is for),
that it comes from the provider's issuer
address, is for this portal and nobody else, has not expired, and answers the
sign-in that this same browser began less than ten minutes ago. For SAML: that
the answer reports success, comes from the provider its metadata names, is
addressed to this portal and answers the request this same browser began; that it
holds exactly one assertion, signed itself or held in a signed response (RSA with
SHA-256), not expired and made for this portal; and that the person is named in
the persistent format. A sign-in has to start at the portal. One started at the
provider is refused. The portal asks a provider only who the person is. When a
sign-in is refused, the page says why and what to change.

**Good to know:**

- A person who signs in this way is not asked for the portal's own second
  factor: ask for one at the provider.
- Passwords keep working beside single sign-on unless you switch them off (see
  below), and the administrator token works when a provider cannot be reached.
- Turning an account off here stops it signing in any way. Removing a person at
  a provider stops that button and leaves their password, so turn the account off
  here as well.
- Pointing a provider at another issuer or metadata address, or removing it, ends
  every account's connection to it.
- Not there yet: signing out at a SAML provider.

**Switching passwords off.** If everybody can sign in through a provider, the
portal can stop taking passwords:

1. Connect your own administrator account to a provider, sign out, and sign in with
   the provider's button.
2. Open **Settings**, find **People sign in with** under **Signing in**, and choose
   **a sign-in provider alone**.

From then on nobody signs in with a name and password, and everybody who had done so
is signed out. New accounts are made by a provider (see
[Accounts from the identity provider](#accounts-from-the-identity-provider)). Where
the portal used to ask for your password again, sign out, sign in again and do it
within ten minutes. API keys keep working. The administrator token still signs in, so
use it if your provider is ever unavailable. If you allow passwords again, the old
ones work as before.

**Encrypted SAML assertions.** An assertion is the provider's message that says who
you are. To have it encrypted, the portal needs a key and a certificate of its own.
Put them in the `--sso-secrets` folder as `saml.key` and `saml.crt`, for example with:

```sh
openssl req -x509 -newkey rsa:3072 -nodes -keyout saml.key -out saml.crt -days 825 -subj /CN=patchbreech
```

Give the provider the portal's metadata address, or upload `saml.crt` there, and
choose RSA-OAEP for the key and AES-GCM for the data. The portal refuses the older
methods, AES-CBC and RSA 1.5, because both can be broken.

**Signing out at the provider.** For an OpenID Connect provider, tick **Signing out
of this portal signs the person out of** that provider too, and add the portal's
address followed by `/login` at the provider as an address to return to. This ends the
person's sign-in for everything else they use there, so it is off unless you choose
it.

These three have not been tried with a real provider yet.

OpenID Connect has been tested in a browser with two providers, with an account
connected and then signed in through each:

| Provider | Issuer address |
|----------|----------------|
| Okta | `https://<your org>.okta.com` |
| Microsoft Entra ID | `https://login.microsoftonline.com/<tenant ID>/v2.0` |

**Okta:** register an OIDC web application with the grant Authorization Code,
and assign it to the people who may sign in. A person whom Okta's own sign-in
policy for the application turns away never reaches the portal: Okta shows them
its own refusal. A policy that asks for a phishing-resistant method is met by
Okta Verify on the computer that signs in, not by a phone.

**Microsoft Entra ID:** register an application for this tenant only, with a
redirect address of the kind Web, and make it a client secret. The client ID is
the application (client) ID. The first time, Microsoft asks each person, or an
administrator for everybody, to agree that the portal may see who they are. A
client secret there ends on the day chosen when it was made: put the new one in
its file.

SAML 2.0 has been tested in a browser with a stand-in provider written for the
tests, which signs its answers as the standard says and also sends every wrong
answer the portal must refuse. It has not been tried against anybody else's
provider.

### Accounts made at a first sign-in

Normally a person needs an account here before they can use single sign-on.
Instead, you can let a provider make the account the first time somebody signs
in, with the role that their groups at the provider give. It is off until you
turn it on, for one provider at a time, under **Admin, Sign-in providers,
Accounts at first sign-in** (this needs the permission to manage accounts):

1. Tick **Make an account at a person's first sign-in**.
2. Name the claim (OpenID Connect) or attribute (SAML) that lists the groups.
   Empty means `groups`. Microsoft Entra's SAML attribute is
   `http://schemas.microsoft.com/ws/2008/06/identity/claims/groups`, and Entra
   lists groups by their object IDs, so put those in the table.
3. Fill in the table, one `group = role` to a line, for example
   `patching-team = operator`. The first line that names one of a person's groups
   counts.

Also turn on your provider's groups claim for this application at the provider:
Okta calls it a groups claim filter, Entra the groups claim of the application.

- A person in no group of the table gets no account and cannot sign in.
- A role that can manage accounts is given by a group only if you also tick that
  a group may give such a role. You can only give roles that hold no more than
  your own.
- The account has no password. Its role follows the table at every sign-in, and
  somebody who has left every listed group is refused and signed out at their
  next sign-in.
- The last account that can manage accounts keeps its role. Accounts that people
  connected by hand keep theirs.
- If you turn the group settings off, or point the provider somewhere else, no
  new account is made.
- A provider that already makes accounts by SCIM (next section) cannot do this as
  well.
- Entra leaves the groups out for a person who is in very many of them (more than
  200 for OpenID Connect, 150 for SAML), and such a person is refused.

In the API, `PUT /api/v2/sign-in-providers/{id}/group-roles`.

### Accounts from the identity provider

The provider can also manage accounts here by itself, using a standard called
SCIM 2.0. Give somebody the portal at the provider, and their account is here
before they first sign in. Remove them there, and it is turned off or deleted
here, and every browser they were signed in with is signed out.

1. **On Sign-in providers**, open **Accounts it makes** beside the provider,
   choose the role a new account gets, and press **Let it make accounts**. The
   page shows a base address and a token. The token is shown only this once.
2. **At the provider**, give both to its provisioning:

   | Provider | Where |
   |----------|-------|
   | Okta | On the integration's Provisioning tab, Configure API Integration. |
   | Microsoft Entra ID | On the enterprise application's Provisioning page. |

   In **Okta**, the base address is the base URL of the SCIM server, and the
   token goes where the method called HTTP Header asks for a bearer token. Then
   under To App turn on Create Users, Update User Attributes and Deactivate
   Users.

   In **Microsoft Entra ID**, the base address is the Tenant URL and the token is
   the Secret Token. In the mapping of users, have `externalId` come from
   `objectId`: it comes from `mailNickname` unless you change it, and the first
   sign-in then finds nobody. Leave the mapping of groups off.
3. **Try one person** first: assign one, wait for the provider to send them, and
   look at **Admin, Accounts**, where the account says which provider keeps it.
   Then have them sign in with the provider's button.

An account that the provider made has no password. Its person signs in through
that provider, and the first time the portal knows them by the identifier the
provider gave as `externalId`: the `sub` of its ID token, the object ID for
Microsoft Entra, or the persistent name of a SAML assertion. It is never matched
by a name or an address, because those can later be somebody else's. If the
first sign-in is refused, compare that identifier with what the provider sends.

**What the provider can reach:** the accounts it made, and those whose person
connected them to it on their account page. Any other account is neither shown
to it nor changed by it. When somebody already has an account made in the portal,
the provider is told so (error 409), and the person connects it to the provider
once. The provider gives no role that holds more than the role of whoever let it
make accounts, and changes no account that does. It cannot take away the last
account that can manage accounts and roles. Everything it does is in the
activity record under `scim:` and its ID.

**What is taken about a person:** `userName`, `externalId`, `displayName` (or
`name`), one of `emails` (the work one, or the primary, or the first), `active`,
and `roles` when **The provider may say the role instead** is on: its value is
the name of a role here. Everything else, a password included, is accepted and
not kept. Groups are not kept: the list is empty, and making one is refused.

The account's name here is what stands before the `@` of its `userName`, with a
number after it when that name is taken. A role given on the Accounts page stays
when the provider does not say roles.

**To keep somebody out, remove them from the portal at the provider.** The
provider has the last word on the accounts it keeps: one you turn off here signs
the person out and stays off only until the provider next says they are active,
one you delete is made again while they are still assigned there, and
**Disconnect single sign-on** lasts only until their next sign-in through it. If
the provider itself can no longer be trusted, press **Stop it making accounts**
first.

**Stop it making accounts** ends the token at once. The accounts stay, and go on
signing in through the provider. Pointing the provider at another issuer or
metadata address, or removing it, does the same and ends every connection too.

The provider has to reach the portal over HTTPS for this. Microsoft and Okta each
describe an agent of theirs for an application that the internet cannot reach.
Neither has been tried here. The requests have been tested as Microsoft's and
Okta's documentation shows them, and not yet against either service.

## Mail, webhooks and reports

### Mail

The portal sends mail through a mail server that you name on the Settings page,
under Mail: the server, its port, how the connection is protected, the address
mail is sent from, and the name to sign in with. The password for that name is a
secret, so you give it in a file when the portal starts:

```sh
patchbreech portal --database-file /etc/patchbreech/database \
  --mail-password-file /etc/patchbreech/mail-password
```

A connection that carries the password is protected, or it is not made. "TLS
from the first byte" is what a mail server offers on port 465. "STARTTLS" is what
it offers on port 587, and the portal gives up when the server does not offer it,
because somebody in the middle could have removed the offer. Either way the
server's certificate must be valid for its name. For a server whose certificate
comes from an authority of your own, start the portal with `SSL_CERT_FILE` naming
that authority's certificate. "Nothing" (no protection) is allowed only for a
mail server on the same machine as the portal.

**Send me a test message**, at the foot of the Settings page, sends one to your
own account's address through the server as saved, and shows what the server
answered.

The portal mails reports to their owners, and tells accounts that asked when
updating stops somewhere ([above](#when-updating-stops)) or how a job went. When
a report's message cannot be sent, the report is still made and kept, and the
Reports page says why no mail went.

### Webhooks

A **webhook** is a web address that the portal calls when something happens: a
channel of a chat tool, or a program of yours. **Admin, Webhooks** adds one and
says what it is told of:

| Event | When |
|---|---|
| `job.started` | A job or a policy has started. |
| `job.finished` | A job or a policy has finished on every device it was for, cleanly or not. |
| `job.waiting` | A job or a policy waits for somebody's approval. |
| `update.critical` | An urgent security update is newly waiting, as described below. |
| `fix.late` | More security fixes are past [their deadline](#deadlines-and-how-long-patching-takes) than an hour before. |
| `attention` | [Updating stopped somewhere](#when-updating-stops), as the mail about it says. |
| `device.added` | A device was added. |
| `signin.paused` | Sign-ins were paused after too many failures. At most one call in ten minutes. |

`update.critical` means a security update is newly waiting somewhere that its
publisher rates critical, or that fixes what attackers are known to use, or that
attackers start to use a vulnerability that a waiting update fixes. What arrives
within a minute is one call, so an update new on five hundred devices is one line.

**The address is a secret.** Whoever has a chat webhook's address can post in
that channel, so you give it in a file. Make a folder that only the portal's
account can read, put each address into a file of its own there, and start the
portal with the folder:

```sh
install -d -m 700 /etc/patchbreech/webhooks
# paste the address as the file's first line
(umask 077; cat > /etc/patchbreech/webhooks/ops-channel)
patchbreech portal --database-file /etc/patchbreech/database \
  --webhook-secrets /etc/patchbreech/webhooks
```

On the page you give the file's name, `ops-channel`, never the address. The file
is read at each call, so a new address needs no restart.

**Where the address comes from.** In Slack, an app with Incoming Webhooks turned
on gives one for a channel. In Mattermost, use Integrations, Incoming Webhooks.
In Microsoft Teams, use a workflow that posts to a channel when a webhook request
is received. Choose which of them it is on the page, because each wants its
message in its own form. Mattermost takes Slack's.

**A program of yours** gets a `POST` with JSON:

```json
{
  "event": "job.finished",
  "at": "2026-12-26T21:04:11Z",
  "text": "Policy \"Security, nightly\" finished on 40 devices: 39 succeeded, 1 failed, 0 never answered.",
  "link": "https://portal.example/jobs/3f2a91c0",
  "data": {"job": "3f2a91c0", "title": "Security, nightly", "result": "not clean", "devices": {"done": 39, "failed": 1}}
}
```

Answer with any status from 200 to 299 within ten seconds, and do the work
afterward. So that your program can tell a call really is from the portal, put a
secret on the file's second line, `whsec_` and then 24 to 64 random bytes as
Base64:

```sh
echo "whsec_$(openssl rand -base64 32)" >> /etc/patchbreech/webhooks/my-program
```

Every call is then signed following the
[Standard Webhooks](https://www.standardwebhooks.com) specification, in the
headers `webhook-id`, `webhook-timestamp` and `webhook-signature`, which its
libraries check in most languages. A call that is sent again has the same
`webhook-id`.

**When a call is not taken**, it waits and is tried again after ten seconds, a
minute, ten minutes, an hour, and then every hour, for a day. Calls behind it
wait too, so they arrive in order. They are kept in the database and go out after
a restart as well. If more than a hundred are waiting, the oldest are dropped. A
call answered with 400, or another refusal of that call alone, is not sent again.
An answer of 410 turns the webhook off. The page shows what the last call came to
and how many wait. A redirect is not followed: put the final address in the file.

An address may be on your own network, and `http://` is allowed for a program on
the same machine. The page marks it, since anybody on the way can read it.

### Goals with a date

At the top of the **Reports** page you can set a goal, such as "no device with a
critical update pending by March 1", for every device or for those with one tag.
The page shows how far along it is:

```
312 of 400 devices are clear (78%), 88 to go; 61 days left.
```

and links to the devices still to go. A device is clear when its last report lists
no waiting update of the goal's kind: critical updates, security updates, or
updates for vulnerabilities that attackers are known to use. A device that has
never reported is counted apart, because what it has waiting is not known. The
count is worked out at most once a minute. A report's mail lists the goals too. A
goal installs nothing: a policy does that. In the API, `GET`, `POST` and `DELETE
/api/v2/goals`.

A report can also be mailed with its spreadsheet attached: tick "Attach the
spreadsheet to that mail" when you set it up, or give `"attach": true`. It is off
unless you ask, because mail is read by whoever handles it on the way. A
spreadsheet over 10 MB is not attached, and the mail says so.

### Tags from a list of devices

**Tags, set tags from a file** reads a CSV file (a plain text table) of device
names and tags, one device to a line:

```
name,tags
web-01,web site:berlin
db-01,database,site:berlin
```

Every field after the name is a tag, or several with spaces or semicolons between
them. The page first shows what would change and names by number each line that
could not be read. Nothing is done until you press **Apply these changes**.

- A device that is there already gets its tags at once.
- A name that no device has yet is kept, and the device gets the tags when it
  joins under that name (capital letters make no difference). The same page lists
  the names still waiting, with **Forget** beside each.
- A list only adds tags. It removes none. A tag that does not exist is made.
- A tag that a rule puts on cannot come from a list.
- The file may be up to 4 MB.

In the API, `POST /api/v2/tags/from-file`.

## Security information

### Vulnerabilities that attackers use

CISA, the United States' cybersecurity agency, publishes a list of
vulnerabilities known to be exploited. The portal fetches the whole list once a
day (about 2 MB) and looks up in it what the devices' waiting updates fix.
Nothing about your devices is sent. What is on the list is marked **exploited in
the wild** and comes first on the Vulnerabilities page, which has a filter for it.
It is also marked on the Patches page, on a device's page, in the spreadsheet and
in the API's answers.

A portal that cannot reach the internet marks nothing and says so in its log once
an hour. Give it a copy that you serve yourself with
`--exploited-list https://files.example.com/known.json` (or
`PATCHBREECH_EXPLOITED_LIST`), or turn it off with `--exploited-list none`.

### Deadlines, and how long patching takes

Under **Settings**, Deadlines, you say within how many days a security update has
to be installed: one number for a vulnerability that attackers are known to use,
and one for each severity. They are off until you set them. A deadline installs
nothing by itself. A policy does that, and the deadline says whether the policy
was quick enough.

On the **Tags** page you say how important the devices with a tag are: low,
moderate or high. A device with several tags is as important as the most
important of them says, and one whose tags say nothing is moderate. A tag can
have deadlines of its own, and of several tags on a device the shortest one
holds.

The **Patching times** page, under Patches, counts by both. For each urgency and
each importance it shows what share was installed by the deadline, the mean and
the median number of days, how many wait now and how many of those are late. You
can look over 30, 90 or 365 days, at every device or those with a tag, see what
is late now, and download it as a spreadsheet. The table follows the example in
section 3.6 of NIST's guide to patch management (SP 800-40r4).

- The days run from the first report in which a device named the update to the
  first in which it no longer did.
- When a newer version comes out before the first was installed, the wait goes on
  and does not start again.
- What a scan could not check is not taken as installed.
- A fix that waits past its deadline counts against the share, a held one too, so
  never installing it hides nothing.
- What was installed is remembered for 400 days, and counting starts when the
  portal first has this page. Earlier installs are not counted.

### How likely a vulnerability is to be attacked

A severity rating says how much harm a vulnerability can do, but not whether
anybody tries. The Exploit Prediction Scoring System (EPSS), kept by a group at
FIRST.org, publishes every day, for each published vulnerability, the probability
that it is attacked somewhere in the next 30 days. The portal fetches the whole
day's scores (about 3 MB), looks up in them what the devices' waiting updates fix,
and sends nothing about the devices.

The score is a column on the Vulnerabilities page, where among vulnerabilities
rated alike the likeliest come first. Press **Likelihood** to see the likeliest of
all first. An update on the Patches page and on a device's page shows the highest
score among what it fixes. The spreadsheet and the API have it too (`epss`, from
0 to 1, and `epss_percentile`, the share of all vulnerabilities that score as low
or lower).

Most vulnerabilities score low: in any 30 days, attackers are seen using only 1.5%
to 3% of all that are published, as FIRST counts them. A score says nothing
about your own network, and a vulnerability marked **exploited in the wild** is
past predicting, so it stays first.

To use a copy that you serve yourself, give
`--epss-scores https://files.example.com/epss.csv.gz` (or
`PATCHBREECH_EPSS_SCORES`): the published file, a gzip-compressed table with the
columns `cve`, `epss` and `percentile`. `--epss-scores none` turns it off.

### Vulnerabilities with no published fix

For Debian and Ubuntu devices the portal also shows the known vulnerabilities
that nobody has published a fix for. Once a day it fetches Debian's security
tracker data and Ubuntu's OVAL files, only for the releases your devices run, and
compares them with the installed packages. Nothing about your devices is sent.
[Vulnerabilities and the inventory](VULNERABILITIES-AND-INVENTORY.md#known-and-nobody-has-published-a-fix-yet)
says what is shown.

To use copies that you serve yourself, give
`--debian-security-data https://files.example.com/debian.json` (the tracker's
data file) and `--ubuntu-security-data https://files.example.com/oval/` (a folder
with files named like `com.ubuntu.noble.cve.oval.xml.bz2`), or set
`PATCHBREECH_DEBIAN_SECURITY_DATA` and `PATCHBREECH_UBUNTU_SECURITY_DATA`. Give
`none` to turn either off. Debian's file is over 100 MB and is fetched again only
when it has changed.

## Running the portal

### Portal options

Variables in this table are written without their prefix: `LISTEN` is
`PATCHBREECH_LISTEN`.

| Portal flag | Variable | Meaning |
|---|---|---|
| `--listen` | `LISTEN` | Address to listen on. Default `127.0.0.1:8480`, this machine only. |
| `--data` | `DATA` | Folder for the log files and the first administrator token. Default `./patchbreech-data`. |
| `--tls-cert`, `--tls-key` | `TLS_CERT`, `TLS_KEY` | Serve HTTPS directly with this certificate. See below. |
| `--behind-proxy` | `BEHIND_PROXY` | A reverse proxy in front provides HTTPS. See below. |
| `--log-server`, `--log-server-ca` | `LOG_SERVER`, `LOG_SERVER_CA` | Send the log on to a log server as well. See [The log on another system](#the-log-on-another-system). |
| `--programs` | `PROGRAMS` | A folder of the program built for each system, which the portal hands out with its install scripts. The container image has one at `/programs`. |

Other options are explained where they are used: `--database-file` under
[Starting the portal](#starting-the-portal), `--mail-password-file` under
[Mail](#mail), `--sso-secrets` under [Single sign-on](#single-sign-on),
`--webhook-secrets` under [Webhooks](#webhooks), and `--exploited-list`,
`--epss-scores`, `--debian-security-data` and `--ubuntu-security-data` under
[Security information](#security-information).

**Serving HTTPS yourself.** With `--tls-cert` and `--tls-key`, the portal knows
it is reached over HTTPS (TLS). Its cookies are only for HTTPS and for its own
name (`Secure`, the `__Host-` prefix), and every answer tells the browser to use
HTTPS for a year (`Strict-Transport-Security`, for the portal's name and the
names below it).

**Behind a reverse proxy.** `--behind-proxy` tells the portal that a proxy in
front handles HTTPS, so it treats itself as reached over HTTPS as above. Give it
only when people really do reach it over HTTPS, or their browsers will not keep
its cookies. The log then names the address the proxy saw, the last one of
`X-Forwarded-For`, so the proxy has to add the client's address there, as nginx
does with `$proxy_add_x_forwarded_for`.

### Agent options

| Agent flag | Variable | Meaning |
|---|---|---|
| `--portal` | `PORTAL` | Address of the portal. Must be `https` unless it is on this same machine. |
| `--enroll-file` | `ENROLL_FILE` | A file that holds a token from the Add a device page, or `-` to read it from what is piped in. Needed the first time only. |
| `--state` | `STATE` | File that holds the device's identity. |
| `--interval` | `INTERVAL` | Seconds between scans. Default 3600. Waits vary by up to a tenth, so that many agents started together do not report together. |
| `--ca` | `CA` | Extra certificate authority to trust for the portal. |
| `--poll` | `POLL` | Seconds between asking the portal for work, varying by up to a fifth. Default 30. |
| `--targets` | `TARGETS` | File listing devices without an agent that this agent looks after. |
| `--proxy` | `PROXY` | Gateway to reach the portal and package repositories through. |
| `--engine-gateway` | `ENGINE_GATEWAY` | On Linux, have Docker, Podman and containerd on this machine fetch container images through the gateway named by `--proxy`. See [Machines with no direct way out](#machines-with-no-direct-way-out). |
| `--update-keys` | `UPDATE_KEYS` | A file of public keys, besides those of patchbreech's makers, that a new version of the agent may be signed with. For programs you build yourself; see [INSTALL.md](INSTALL.md), "Signed updates". |
| `--allow-scripts` | `ALLOW_SCRIPTS` | Let the portal run its saved scripts on this device. |
| `--allow-reboot` | `ALLOW_REBOOT` | Let the portal restart this device. |
| `--allow-software` | `ALLOW_SOFTWARE` | Let the portal install, uninstall and roll back software by name on this device, and on the devices it looks after over SSH. |
| `--run-before` | `RUN_BEFORE` | Full path of your own program to run before everything else a job does here. A failure stops the job. Needs `--allow-scripts`. |
| `--run-after` | `RUN_AFTER` | Full path of your own program to run after everything else a job does, also when the job failed. Needs `--allow-scripts`. |
| `--once` | | Scan, report, do any waiting work once, then exit. |

The Settings page can also set how often all agents scan.

### How the portal and agents stay safe

- Agents connect out to the portal and listen for nothing.
- The portal stores every secret only as a hash (a scrambled form).
- A report carries names and versions, never settings.
- Work is sent only as a few fixed kinds of step. Scripts, restarts and changes
  to named software need the device's own consent.
- The portal's pages load nothing from other sites, and run only two small
  scripts that the portal serves itself: one for choosing from long lists and one
  for placing a picture.

### Secrets

Give every secret to patchbreech in a **file**. A flag that ends in `-file` names
it, or the variable of the same name. Container secrets and service credentials
are files too (`/run/secrets/...`, systemd's `LoadCredential=`), only the program
reads them, and they do not show in the list of running programs.

A secret typed into the command that starts patchbreech is refused, and nothing
is done with it: `--database` with an address that has a password in it, and
`--enroll`. Every user of the machine can read a command line while the program
runs, and it stays in the shell's history. The message says which flag takes the
file instead.

The database's address and the enrollment token are also accepted in the
environment variables `PATCHBREECH_DATABASE` and `PATCHBREECH_ENROLL_TOKEN`.
The environment is passed on to every program the portal or agent starts, so the
log says once at each start how to give the secret in a file instead. A backup
holds the hashes and the saved scripts: keep it where only you can read it.

| Secret | How it is given | Where it is kept |
|---|---|---|
| The database's address (with its password) | `--database-file`, `PATCHBREECH_DATABASE_FILE` | Nowhere: read at each start and never logged. |
| An agent's enrollment token | `--enroll-file`, `PATCHBREECH_ENROLL_FILE`; `-` is standard input | In the portal as a hash while it can still be used. Shown once, when made. |
| The administrator token | Written to `admin-token` in the data folder at first start, and by `portal new-admin-token <file>` | In the portal as a hash. |
| An agent's identity | Made at enrollment | In the agent's state file, for its owner only (mode 0600), and in the portal as a hash. |
| The mail server's password | `--mail-password-file`, `PATCHBREECH_MAIL_PASSWORD_FILE` | Nowhere: read at each start. |
| An OpenID Connect provider's client secret | A file in the `--sso-secrets` (`PATCHBREECH_SSO_SECRETS`) folder | Nowhere: read at each sign-in. |
| A webhook's address and signing secret | A file in the `--webhook-secrets` (`PATCHBREECH_WEBHOOK_SECRETS`) folder | Nowhere: read at each call. |
| The token a sign-in provider makes accounts with | Made on the Sign-in providers page, shown once | As a hash. |
| A password, an API key, a session | Typed on a page, or shown once on the page that made it | As a hash. |
| The TLS key, when the portal serves HTTPS itself | `--tls-key`, a file | Nowhere: read at each start. |

More about some of these:

- The administrator token file is readable only by its owner (mode 0600). Read
  it, keep the token somewhere safe, then delete the file.
- An enrollment token is kept until it has added the machines it was made for,
  its last day has passed, or it is withdrawn.
- The mail password is not on the Settings page, in the database or in a backup.
- The Sign-in providers and Webhooks pages hold only the file's name, never the
  secret, and neither the database nor a backup holds it. No message and no log
  line says more of a webhook's address than its host.
- The token a sign-in provider makes accounts with opens `/scim/v2/<ID>/` for
  that provider and nothing else.
- An API key is never shown again.

**Replacing secrets.** Replace one at once when somebody may have seen it, and
when a person who knew it leaves. Replace those that never end by themselves once
a year.

| Secret | Ends by itself | Replaced by |
|---|---|---|
| The database's password, the mail server's, the TLS key | Never | Changing it there and in its file, then starting the portal again |
| The client secret of a sign-in provider | When the provider says | Writing the new one to its file: the next sign-in reads it |
| A webhook's address and signing secret | Never | Writing the new one to its file: the next call reads it |
| The token a sign-in provider makes accounts with | Never | **Make a new token** on the Sign-in providers page: the old one stops at once |
| An enrollment token | After its hours, or once it has added its machines | Making another; withdraw one you do not need on the Devices page |
| An agent's identity | Never | Ending the device's access and adding the machine again |
| The administrator token | Never | `portal new-admin-token <file>`, which ends the old one and its sessions |
| A password | Never (changing it for no reason makes passwords worse) | Its owner or an administrator; this signs the account out everywhere |
| A second factor's key | Never | Turning it off and setting it up again |
| An API key | On its last day, chosen when it is made | Making another, then withdrawing the old one |
| A session | After the hours or days the settings say | Signing in again |
| The keys patchbreech releases are signed with | Never | Its makers: every program knows two, one in reserve for the day the other is lost or given away |

### The log on another system

A portal started with `--log-server tls://logs.example:6514` sends every line of
its log on to that server as it is made: every sign-in and refused sign-in,
everything a person or a program changed, every job and how it ended, and the
portal's own troubles. The gateway takes the same option. It is set where the
program is started and not on a page, so nobody whose actions are recorded can
switch it off in the portal.

A line is a syslog message (RFC 5424, the common log format) whose text is the
line as the Logs page shows it, in `key=value` pairs. Its kind is `activity` for
what somebody did, with `who`, `request` for a request and `log` for the rest.
Activity uses the syslog facility for an audit (13), everything else the one for
services (3). Over TLS each message goes after its length (RFC 5425), over plain
TCP each ends with a new line. `udp://` and `tcp://` are for a server on the same
machine or a network you trust: they are not encrypted, and the log says so.

Any log server or SIEM (security monitoring system) that takes these standards
takes the portal's log. Set its syslog input to RFC 5424, and over TLS to
messages with their length in front. In rsyslog that is the `imtcp` module with
TLS on a port of its own, and a rule for `$programname == 'patchbreech-portal'`,
or `patchbreech-gateway` for the gateway.

The portal never waits for the log server. While it cannot be reached, up to
10,000 lines wait in memory and are sent when it is back. Beyond that the newer
ones are left out, and a line says how many. A line that was on its way as a
connection broke can be lost, since syslog has no receipt. The log files have all
of them. A server certificate that does not match its name is refused.
`--log-server-ca` names an authority of your own.

### Watching the portal

**Is it working?** `GET /health` answers `200` and `{"status":"ok"}` while the
portal can save what it is told, and `503` with the reason while its database does
not answer. It needs no key, says nothing else and does not load the database, so
a load balancer, Kubernetes or a monitoring check may ask it every few seconds.

**Numbers over time.** `GET /api/v2/metrics` gives the Dashboard's counts and the
portal's own in the text format that Prometheus and most other monitoring systems
read. It needs an API key with **Overview** at read; add **Vulnerabilities** at
read for the waiting vulnerabilities by rating. Put the key in a file that only
Prometheus can read:

```yaml
scrape_configs:
  - job_name: patchbreech
    scheme: https
    metrics_path: /api/v2/metrics
    scrape_interval: 1m
    authorization:
      credentials_file: /etc/prometheus/patchbreech.key
    static_configs:
      - targets: [portal.example]
```

Some numbers worth an alert:

| Number | When |
|---|---|
| `patchbreech_portal_can_save` | it is 0 |
| `patchbreech_devices{state="not_reporting"}` | it grows |
| `patchbreech_vulnerabilities_exploited_pending` | it is above 0 for a day |
| `patchbreech_policies_needing_attention` | it is above 0 |
| `patchbreech_devices_with_updates_waiting_too_long` | it is above 0 |
| `rate(patchbreech_portal_failed_attempts_total[5m])` | somebody guesses passwords or keys |

`patchbreech api metrics` prints the same, for a system that reads such numbers
from a file.

## The API

Everything the pages show, and the everyday things they do, are also available as
JSON under `/api/v2`, for a dashboard, a monitoring check, a script or a ticket
system. A program signs in with a **key** that a person makes on their own account
page. The key acts as that person, with their role and under their name in the
record, and can be revoked there.

- A key has a level in each area of the portal: no access, read, or read and
  write. What it was not given it can neither read nor do. The areas are devices
  and their waiting updates, installing, restarting, running saved scripts, jobs
  and policies, the inventory, vulnerabilities, tags, the activity record and the
  overview.
- A key is for every device, for those with chosen tags, or for devices chosen by
  name. Other devices answer as if they did not exist.
- It ends in 7, 30, 60 or 90 days, on a day you choose, or never. The account page
  marks one that is close to its end.
- Its permissions cannot be changed. Make another and revoke the old one.
- It never does more than its owner's role allows at the moment of each request,
  and an account whose role may not make API keys has none that work.
- A refused request says in a sentence which permission and level the key lacks,
  and `GET /api/v2` tells a key what it holds. A key made before these levels
  existed keeps doing what it could.

```sh
curl -s -H "Authorization: Bearer $KEY" https://portal.example/api/v2/overview
curl -s -H "Authorization: Bearer $KEY" -d '{"updates":"security","only":"routine"}' \
  https://portal.example/api/v2/devices/$ID/install
```

[API.md](API.md) has every path, field and status. An API key is not made through
the API, and what is a person's own (a profile, a second factor, sessions, saved
views) is not in it: you do those on a page.
