# The portal and its agents

The pages, starting a portal, putting agents on machines, accounts and
roles, secrets, mail, devices that cannot run an agent, and the API.

## The pages

The menu at the side has eight entries and never has to be scrolled:
Dashboard, Devices, Patches, Inventory, Jobs, Tags,
Reports and Admin. An entry that is more than one page shows its pages as
tabs at the top of each of them: Patches has
what no policy covers, what is held and the vulnerabilities; Inventory has the assets, the software, the
containers, the end of support and the software rules; Jobs has the
policies and the scripts; Admin has the settings, the accounts, the roles,
the activity record and the logs. You see only the entries and tabs your
role may use.

| Page | What you do there |
|---|---|
| **Dashboard** | One page for where the fleet stands and how it has gone. First, now: how many devices are up to date, have updates or security fixes pending, need a restart or have stopped reporting, and what the last week's jobs did; every count of devices leads to exactly those devices. These are counted of the devices reporting now: one that has stopped reporting is counted as that alone, not by a report weeks old. Then, over a month, a quarter or a year: the part of your devices that is up to date and the part with no security fix pending, how long updates waited before they were gone from a device (by how serious their publisher rated them), how many published vulnerabilities had a fix waiting, and what your jobs installed and what failed. Then what is pending by kind of update and by system, and how each tag of a group you choose, such as every site or every ring, stands and compares with where it was. Download the numbers as a spreadsheet. |
| **Devices** | Find a device, see what it is missing and which tags it carries, add a new one, and download the devices you found as a spreadsheet. Put the list in another order: by name, the one silent longest first, or the most pending first. Tick several devices, or all that a search leaves, and check them for updates, put a tag on them or take it off, or open a job for them. |
| **A device** | Tick updates and install them, install only the security fixes or everything, check again, run a saved script, restart it, and set its tags. **Packages** opens everything installed on it, with the update that waits for each package beside it: tick the packages and update those. |
| **Vulnerabilities** | Every published vulnerability that a pending update fixes, the most serious and most widespread first, with the updates that fix it and how many devices still wait, a count that leads to those devices. Each update's own publisher is the source; nothing is guessed. Download it as a spreadsheet. Those attackers are known to use, by the list CISA publishes, come first and are marked **exploited in the wild**, here and on the Patches page and a device's own. |
| **Inventory** | Find a device by maker, model, serial number, system or address, and a piece of software by name across every device, with the versions in use, on how many devices it is, a count that leads to them, and on how many an update waits for it; **Update everywhere** opens a job for those devices. A package whose updates go by more than one name (two architectures, two branches of a flatpak) shows each name with its own count and its own button. Download either as a spreadsheet. |
| **Containers** | See which containers run on which device, from which image, what system each is built on and how many packages are inside it, and which could not be read and why. Open one for its packages and their versions. Filter by device, by system and by a name, a package's included, and download it as a spreadsheet. |
| **End of support** | See which devices run a system its publisher no longer supports, which will within half a year, and which cannot be placed, each with the date, the days left and the publisher's own page. Download it as a spreadsheet. |
| **Software rules** | Say what must not be installed, what must be, and what must be at least a version, everywhere or on the devices of one tag, and see which devices break each rule and which could not be checked. A rule reports; it changes nothing on a device. |
| **Not covered** | See every pending update that nothing here will install, and why: its device has no policy, no policy on the device takes it, or it cannot be installed without a person. Each line counts its devices and leads to them, the Dashboard page counts the devices, and a device's own page says beside each such update why each policy leaves it. Filter by reason, search by name, download it as a spreadsheet. |
| **Patches** | See every pending update across every device, security fixes first, each marked with what installing it takes and with how many devices need it, a count that leads to them. Filter by that mark, tick some and install them now on every device that needs them, or turn them into a job. Download the list as a spreadsheet. |
| **Policies** | Make the standing rules that patch by themselves, see what each would install if it ran now, and approve the ones that ask first. |
| **Jobs** | Plan work: which devices or tags, which updates, scripts before and after, now or once or on a schedule, a window, retries, a restart if one is needed, and a roll-out across the devices. |
| **A job** | Watch it run device by device, read each step's output, run it again, copy it or delete it. See how many of its runs failed, are under way and are done, and narrow the list to any of those. A roll-out shows which devices are done, working and held. |
| **Scripts** | Keep the scripts that jobs run before and after installing. A device runs them only if its agent was started to allow it. |
| **Tags** | Group devices: tags you put on by hand, and tags a device gets by itself from a rule, such as its system or having a security fix pending. A name with a colon in it, such as `site:berlin`, puts the tag in a group, here `site`, and the page is browsed a group at a time and searched. Each tag says how many devices carry it, and the count leads to them. |
| **Reports** | Have the portal make the spreadsheet of a list, whole or as one of your saved views narrows it, every day, week or month, and keep the newest few here to download. A report is made as its owner would be shown the page, so it holds only what its owner may see. Tick "Send me mail when it is made" and the portal mails you each time: that it was made, how many lines it has, and a link to this page. The report itself is not attached, so whoever follows the link signs in. |
| **Activity** | Read what was done, by whom, newest first, a page at a time for as long as it is kept; search it by what was done, by who did it and by day; download what you found as a spreadsheet. |
| **Logs** | Read the portal's own log and each device's, a day at a time for as long as they are kept, filter by level, search the whole of a day for a piece of text, find a device's log by its name, and download, when something has gone wrong. Admins only. |
| **Settings** | Change what the portal does without restarting it: how long logs are kept and how much is written, how often agents scan, how long a session and a token last, when sign-ins pause, when a silent device is given up on, and three rules for cleaning up. Two are off until you set them: ending the access of a device that has been silent for long, and removing jobs that ran once long ago. The third is on from the start: a device is removed altogether 30 days after its access was ended, with its runs and the devices it looked after, and you can change the days or switch it off. The page says what the next daily pass would take before it takes it. Every value is checked, shows its default and can be put back. Admins only. |
| **Accounts** | Give each person a name, an email address, a password and a role, turn a second factor off for someone who lost theirs, and end an account's connections to sign-in providers. |
| **Sign-in providers** | Add your organization's identity providers, by OpenID Connect or SAML 2.0: each is one more button on the sign-in page. The page says whether each can be used, what is missing if not, and the addresses to give the provider. Admins only. |
| **Roles** | Make, change and delete roles: each is a name and a level (no access, read, read and write) in every area of the portal. Viewer, operator and admin are built in. |
| **The long lists** | Devices, patches, vulnerabilities, the inventory, software, containers, tags, end of support, a job's runs and the activity record are read through a page at a time, and each says which lines of how many it shows. Narrow one of them, by a search, a tag or a filter, and save what it shows under a name: the view is then one press away above that page, and yours alone until you share it. Jobs, policies, scripts, accounts and roles are listed whole. |
| **Your account** | Click your name. Everything that is yours alone is here: the name you are shown by, your email address, your picture, the views you saved, how the portal looks to you (one of ten color themes drawn from the banner, each in a dark and a light version, and dark, light, or the same as your device), your password, your second factor, and the browsers you are signed in on, with a button to sign out of the others. Your appearance is kept with your account and follows you to every browser. |
| **Sign in** | With an account's name or its email address, a password and a code if the account has a second factor, with a box to stay signed in on that browser; with one button through an identity provider of yours, once it is added and you have connected your account to it; or, on the other side of the switch, with the administrator token. |

## The portal and its agents

```sh
# On the machine that will hold the portal, with a PostgreSQL database for it:
./patchbreech portal --listen 127.0.0.1:8480 --data /var/lib/patchbreech-portal \
  --database-file /etc/patchbreech/database
```

The portal keeps everything in one PostgreSQL database, which it reaches
with a client of its own. The file named holds the database's address, as
`postgres://user:password@host:5432/name?sslmode=verify-full`. A file is
how every secret is given to patchbreech ([Secrets](#secrets) says why);
`PATCHBREECH_DATABASE_FILE` names the file from the environment. The
portal makes its tables when it starts. It refuses
`sslmode=require` on its own, which encrypts without proving which server
answers: use `verify-full`, or say what `channel_binding` is to be.

One portal writes to a database at a time. While the database cannot be
reached, pages answer 503 and agents send again what was not taken. The
data folder holds the log files and, on first start, the administrator
token. A portal from a version that kept files there is read into the
database once, when a portal is first started on an empty database with
`--data` naming that folder. `docs/BACKUP.md` says how to back a portal
up, restore it and move it.

On first start the portal writes an administrator token to the file
`admin-token` in its data directory. Sign in with it, choose *Add a device*,
and run the command it shows on each machine. Should the token be lost and
no admin account be left to sign in with, stop the portal and run
`patchbreech portal new-admin-token <file>` with the database's address:
it writes a new token to that file and ends the old one.

```sh
echo <token> | patchbreech install agent --portal https://portal.example --enroll-file -
```

That installs the agent as a service. The token is read from standard
input, so it is not in the machine's list of running programs.
`--enroll-file /path/to/file` reads it from a file instead. A token
enrolls one machine and lasts a day unless you make one for many
machines ([Installing it](#installing-it-on-one-machine-or-ten-thousand)).

The agent scans the machine, reports what is pending, and repeats every hour
(`--interval`). The portal lists every device, when it last reported, what
is pending on it, how much of that is security fixes, and whether it needs
a restart. It shows a device as having stopped reporting once two scans are missed.

### Installing it, on one machine or ten thousand

Every way below ends the same: the agent is a service that starts with
the machine and is started again if it stops, and the machine is on the
Devices page.

**One token for a whole site.** On the Add a device page, make a token
that enrolls as many machines as you say (up to 100,000), for a day, a
week, a month or ninety days, and gives each the tags you choose. The
page lists the tokens in force with how many machines each has enrolled,
and withdraws one at once. Put the token in a file your deployment tool
can read; every way below takes it from that file.

**One line, nothing to carry.** The portal hands out its own program. On
Linux and FreeBSD:

```
curl -fsS https://portal.example/install.sh | sudo sh -s -- --enroll-file /path/to/token
```

On Windows, in PowerShell opened as administrator:

```
Invoke-WebRequest -UseBasicParsing https://portal.example/install.ps1 -OutFile install.ps1
powershell -ExecutionPolicy Bypass -File .\install.ps1 --enroll-file C:\path\token.txt
```

The script works out which program the machine needs, fetches it from
your portal, checks it against the portal's SHA-256 sum, and installs it.

**A package, for the tool you already deploy with.**

| For | Package | Installed by |
|---|---|---|
| Debian, Ubuntu and relatives | `patchbreech_<version>_amd64.deb`, `_arm64.deb` | apt, Ansible, Puppet, a repository of your own (`tools/repository.sh` builds one, signed when you give it a key) |
| Red Hat's family | `patchbreech-<version>-1.x86_64.rpm`, `.aarch64.rpm` | dnf, Ansible, Puppet, Satellite, a repository of your own (`tools/repository.sh`, with each package signed too when you give it a key, so dnf checks the package as well as the index) |
| Windows | `patchbreech-agent-<version>.msi` | Group Policy, Intune, Configuration Manager |

A deployment tool writes the portal's address and the token to two files
and installs the package; the package starts the agent, which enrolls the
machine. On Windows it is one command with no window:

```
msiexec /i patchbreech-agent-<version>.msi /qn PORTAL=https://portal.example TOKENFILE=C:\path\token.txt
```

**One command, where you already have the program.** It installs any
part (agent, gateway or portal) as a service of the machine's own service
manager:

```
patchbreech install agent --portal https://portal.example --enroll-file token.txt
```

| Way | Proved by installing a real agent on |
|---|---|
| One line from the portal | Ubuntu 24.04, Alpine 3.20, FreeBSD 15 and Windows 11 with Microsoft Defender on |
| `.deb` | Ubuntu 24.04, with apt |
| `.rpm` | Rocky Linux 9.4, with dnf |
| `.msi` | Windows 11 with Microsoft Defender on |
| `patchbreech install` | Ubuntu 24.04 (systemd), Alpine 3.20 (OpenRC), FreeBSD 15 (rc.d), Windows 11 (a Windows service) |

Not there yet: the project's own release files are not signed (you sign
the `.rpm` packages and your repository with a key of yours), the project
hosts no package repository (you build your own from the packages), and
the arm64 packages are built and have been installed nowhere. `docs/INSTALL.md` has every option.

### What you can do from the portal

- **On a device's page:** check for updates now; tick updates and install
  them; install only the security fixes, or everything; run a saved script;
  restart the device; put manual tags on it; see the work it has done.
- **Jobs:** a job is a title, the devices and tags it applies to (with tags
  to leave out), up to five actions before, the updates to install, up to
  five actions after, and when. Updates are chosen as security fixes only,
  everything, or names matching a pattern, of every kind or of chosen
  kinds. A job runs now, once at a set time, or on a schedule; it can be
  disabled, started by hand, copied and deleted. Each run records, per
  device, what every step did, each update installed with its old and new
  version, and the output of each script.
- **Windows:** a job has a window. A device that has not started the work
  inside it does not start at all.
- **Failure handling:** stop at the first failed step or carry on; retry
  failed updates a set number of times. An update counts as installed only
  if a fresh scan no longer lists it, whatever the installer said. When the
  installer reported a failure, an update that is no longer listed is not
  taken for installed either: the agent looks at the machine (apt, dnf, yum,
  zypper, apk, containers and winget's PowerShell module can be asked) and
  records it as installed or failed by what is there. Where nothing can
  tell, it is recorded as **unconfirmed**, a state of its own that the
  job's page explains and the Dashboard counts apart from installed and
  failed. A failed update says why: what was found on the machine, how the
  install ended, and the end of what the installer printed, the package's
  own script included. An installed update whose install script reported
  an error says so beside it.
- **Roll-out:** a job reaches its devices all at once, one first and then
  the rest, or one at a time, in order of name. The next devices get their
  turn only when the ones before finished cleanly; otherwise the roll-out
  stops and the devices still waiting are skipped.
- **Restarts:** never, only if an update requires it, or always. A machine
  that runs virtual machines shuts them down first and starts them again
  after it: see "Restarting a machine with virtual machines on it".
- **Scripts:** a library of saved scripts, for sh or PowerShell. Exit status
  0 is success, 12 cancels the rest of the job on that device, anything
  else is a failure.
- **Tags:** manual tags you put on devices, and dynamic tags with a rule
  (operating system, processor, name pattern, kind of update, has a
  security fix pending, has anything pending, needs a restart, has nothing
  pending). A new portal starts with a set of dynamic tags. Tags are worked
  out again at each run, so a recurring job follows devices as they change.
- **Patches:** every pending update across all devices and who needs it.
- **Activity:** every change an operator made, every job started and every
  result returned.

Two things a device does only if its own agent was started to allow them,
whatever the portal asks: running scripts (`--allow-scripts`) and restarting
(`--allow-reboot`). An agent that is not running as administrator cannot
install system packages and says so.

In these tables a variable is written without its prefix: `LISTEN` is
`PATCHBREECH_LISTEN`.

| Portal flag | Variable | Meaning |
|---|---|---|
| `--listen` | `LISTEN` | Address to listen on. Default `127.0.0.1:8480`, this machine only. |
| `--data` | `DATA` | Directory for the portal's state. |
| `--tls-cert`, `--tls-key` | `TLS_CERT`, `TLS_KEY` | Serve HTTPS directly with this certificate. |
| `--behind-proxy` | `BEHIND_PROXY` | A reverse proxy in front terminates TLS. |
| `--programs` | `PROGRAMS` | A folder of the program built for each system, which the portal hands out with its install scripts. The container image has one at `/programs`. |

| Agent flag | Variable | Meaning |
|---|---|---|
| `--portal` | `PORTAL` | Address of the portal. Must be `https` unless it is this same machine. |
| `--enroll-file` | `ENROLL_FILE` | A file that holds a token from the portal's Add a device page, or `-` to read it from standard input. Needed the first time only. |
| `--state` | `STATE` | File that holds the device's identity. |
| `--interval` | `INTERVAL` | Seconds between scans, give or take a tenth: each agent's waits have a random part, so that a fleet started together does not report together. Default 3600. |
| `--ca` | `CA` | Extra certificate authority to trust for the portal. |
| `--poll` | `POLL` | Seconds between asking the portal for work, give or take a fifth. Default 30. |
| `--targets` | `TARGETS` | File listing devices without an agent that this agent looks after. |
| `--proxy` | `PROXY` | Gateway to reach the portal and package repositories through. |
| `--update-keys` | `UPDATE_KEYS` | A file of public keys, besides those of patchbreech's makers, that a new version of the agent may be signed with. For programs you build yourself; see docs/INSTALL.md, "Signed updates". |
| `--allow-scripts` | `ALLOW_SCRIPTS` | Let the portal run its saved scripts on this device. |
| `--allow-reboot` | `ALLOW_REBOOT` | Let the portal restart this device. |
| `--once` | | Scan, report, do any waiting work once, then exit. |

What keeps this safe: agents connect outward and listen on nothing; every
secret is stored by the portal only as a hash; a report carries names and
versions, never settings; work is sent as one of five fixed kinds of step;
scripts and restarts need the device's own consent; and the portal's pages
load nothing from any other site, and run only two small scripts that the
portal itself serves, for choosing from long lists and for placing a
picture.

### Secrets

Every secret you hand to patchbreech as it starts is handed over the same
way: in a file, named by a flag that ends in `-file` or by the variable of
the same name. A file is what a container's secrets and a service's
credentials are (`/run/secrets/...`, systemd's `LoadCredential=`), only the
program reads it, and it is in nobody's list of running programs.

| Secret | How it is given | Where it is kept |
|---|---|---|
| The database's address, which holds a password | `--database-file`, `PATCHBREECH_DATABASE_FILE` | Nowhere: read at each start. Never logged, never repeated in a message. |
| An agent's enrollment token | `--enroll-file`, `PATCHBREECH_ENROLL_FILE`; `-` is standard input | In the portal as a hash, until it has enrolled the machines it was made for, its last day has passed or it is withdrawn. Shown once, when it is made. |
| The administrator token | Written by the portal at its first start to `admin-token` in its data folder, for its owner alone to read (mode 0600), and by `portal new-admin-token <file>` | In the portal as a hash. Read the file, keep the token somewhere safe, delete the file. |
| An agent's identity | Made at enrollment and written to the agent's state file, for its owner alone (mode 0600) | In the portal as a hash. |
| The password the portal signs in to its mail server with | `--mail-password-file`, `PATCHBREECH_MAIL_PASSWORD_FILE` | Nowhere: read at each start. Not on the Settings page, where the rest of mail is, and not in the database or a backup. |
| The client secret each OpenID Connect identity provider gave the portal, for single sign-on | A file of its own in the folder named with `--sso-secrets`, `PATCHBREECH_SSO_SECRETS` | Nowhere: read from its file at each sign-in. The Sign-in providers page holds the file's name, never the secret, and neither the database nor a backup holds it. |
| A password, an API key, a session | Typed on a page, or shown once on the page that made it | As a hash. An API key is never shown again. |
| The TLS key, when the portal serves HTTPS itself | `--tls-key`, a file | Nowhere: read at each start. |

A secret typed into the command that starts patchbreech is refused, and
nothing is done with it: `--database` with an address that has a password
in it, and `--enroll`. A command line can be read by every user of the
machine for as long as the program runs, and it stays in the shell's
history. The message says which flag takes the file instead.

The database's address and the enrollment token can still be given as they
are in the environment, in `PATCHBREECH_DATABASE` or
`PATCHBREECH_ENROLL_TOKEN`, as they were before this rule. The environment
is handed down to every program the portal or the agent starts, so a
secret given that way is used and the log says, once at each start, how to
give it in a file instead. A backup holds the hashes and the saved scripts: keep it
where only you can read it.

### When updating stops

Updating can stop without anything failing, and then nothing says so: a
machine goes quiet, a package source stops answering, an update waits for
weeks because nothing that runs takes it, a policy is left covering no
device. The Dashboard page counts each of these, and each count leads to
the devices or the policies it is about:

- devices that have **stopped reporting**;
- devices that **could not check everything**, with the reason on each
  device's page;
- devices **where an update has waited 30 days or longer**, whatever the
  reason: no policy covers the device, the update is held back, or what
  should install it has stopped. The days are a setting, and nought
  switches the count off;
- **policies that are not doing their work**: one that covers no device,
  one whose run was not approved in time, one whose last run no device
  took. The Policies page says which it is.

To be told by mail, tick "Tell me by mail when updating stops somewhere" on
your account page; the account needs an email address and a role that may
see the devices. The portal looks every ten minutes and sends one message
when something new needs attention, with what is new, where to see it and
how things stand in all. It never sends one message a device, and what you
were told of is not sent again. So that a laptop switched off overnight is
not news, mail about a silent device waits until it has been silent for 24
hours, and mail about a kind of update that cannot be checked for 24 hours
too; both are settings, under Watching. A message that could not be sent is
tried again at the next look, and your account page says why it could not.

### What nothing installs

A policy installs what it chooses on the devices it covers, and says
nothing of the rest. The rest is where updates are forgotten: a machine
that was never put under a policy, a program from its publisher's own
repository on a machine whose policy installs security fixes only, a
kernel on a machine whose policy leaves whatever needs a restart, a
package held back, a container pinned by digest. Each of those stays
pending for as long as nobody looks.

The **Not covered** page, under Patches, lists every one of them. A
pending update is covered when a policy that is switched on covers its
device and would choose it; everything else is on the page, with one of
three reasons, and after them a fourth kind of line that is no pending
update at all:

- **on a device no policy covers**;
- **taken by no policy on its device**: the device has policies, and each
  of them leaves this update. The device's own page says why beside the
  update, one sentence a policy, such as "Nightly: it installs security
  fixes only, and this is not marked as one";
- **cannot be installed automatically**, with what the machine says of
  it: held back, pinned, started from an image that names no tag;
- **known to no package manager**: a program put on the machine by hand.
  A scan looks at what stands in `/usr/local/bin`, `/usr/local/sbin` and
  `/opt` and asks the machine's package manager who owns each; what
  nobody owns is reported as software of the kind `file`, by its path,
  with the day it was last changed. Nothing can say whether a newer one
  exists, which is why it is listed: somebody installed it once, and
  nothing has looked at it since. A link to a file a package owns is
  that package's and is not listed, and in `/opt` a folder is one line.
  Inside a container nothing is looked for: what an image holds is the
  image's, and a container's list is its packages.
  On Windows it is a program installed for the whole machine that winget
  matched to none of its sources: `winget list` gives such a program an
  identifier of its own making and names no source for it, and the agent
  reads that. It is listed by the name Windows shows, as software of the
  kind `windows`. When winget could not search a source, or its listing
  names no source at all, nothing is marked, because then every program
  would look unknown.

A line is one update of one version and one reason, with how long it has
been pending and on how many devices, a count that leads to exactly
those. An update a policy will install once it has waited the days the
policy waits, or once somebody approves the policy's run, is covered and
not listed. The Dashboard page counts the devices that have something on
the page, and nothing when there are none.

The page lists what is pending, so it is only as whole as the scans: a
kind of update a device could not check is not here, and that device is
counted as one that could not check everything. The count on the
Dashboard page is of devices with a pending update on the page; a
program put there by hand is on nearly every machine and counts for
none. What is found by hand-put programs is proved on Debian, Ubuntu,
Alpine, Fedora, Rocky Linux, Amazon Linux 2, openSUSE Leap, Arch Linux
and OpenWrt, and on FreeBSD 15.0, where a scan listed a file put into
`/usr/local/bin` by hand and none of the files there that a package
owns.
On Windows a program installed for one person is looked at as that
person, signed in or not, and the page says whose it is. A program of
the Microsoft Store is held against the Store's own catalog (`msstore`).

### The agent's own program

A portal started with `--programs` hands out the program for each system,
and an agent asks it with each scan whether that is newer than itself. If it
is, the device has one more pending update, of the kind `patchbreech`, and a
job or a policy installs it as it does any other. So the portal is updated
first and its agents follow, by the same tags, windows and rollouts.

What was downloaded has to have the portal's sum, run on the machine and say
the version it was offered as before it takes the old program's place. The
agent finishes its job and hands over the result, and then goes on as the new
program. When that one has not reached the portal within ten minutes, or was
started three times without reaching it, the old program comes back, and the
update is held back for a day with that reason. An agent that was installed
from a package is left to its package. A Windows service is started again
within a minute; elsewhere the agent does not stop.

### Software that runs from a Git checkout

An administrator says in Git's own settings for the machine which checkouts
are kept up to date, and what runs once the files are new:

```sh
git config --system patchbreech./opt/app.follow main
git config --system patchbreech./opt/app.after 'systemctl restart app'
```

`follow` is a branch, or a line of version tags as for a container: `1.2`
goes from v1.2.0 to v1.2.3 and not to v1.3.0, and `any` takes every newer
version. A branch whose name looks like a version is written
`branch:1.2`. The remote is the one called `origin`.

A scan asks the remote and writes nothing. An update only ever goes forward:
a checkout with changes that are in no commit, or with commits its branch
does not have, is left as it is and listed with that reason. When what runs
afterward fails, the checkout goes back to where it was and it runs again.
Git runs as the account that owns the folder, without the repository's own
hooks.

### Programs from their maker's release page

A tool in `/usr/local/bin`, or an installer for Windows that winget does not
know, has nothing that says where its next version comes from. The **Vendor
releases** page, under Patches, is where you say it, once for each program:

- where the program is, and what makes it print its version;
- where the newest version is named: a repository on GitHub, whose newest
  release counts, or an address whose answer has the version in it. It can
  stay on a line, such as 1.36. Where one repository releases several
  programs, you say how the tags of this one begin, such as `cli-v`;
- what the file is called, with `{version}` and the machine's architecture
  filled in, and which file in it is the program when it is an archive
  (`.zip`, `.tar.gz` or `.tar.bz2`). A program that is only made smaller
  (`tool.gz`, `tool.bz2`) is unpacked as it is;
- how the file is checked: by the sum its maker published (SHA-256 or
  SHA-512), by a signature made with the maker's key, or on Windows by who
  signed it. Nothing is installed that cannot be checked;
- whether it is an installer that is run, or the program itself. An
  installer inside an archive is run with everything that is beside it
  there, and a `.msi` is given to Windows Installer. When it ends with the
  status that says a restart completes it, the update counts as installed
  and waits for that restart. The two statuses of Windows Installer are
  known, and you can name another;
- what runs once it is in place, such as a restart of its service, and what
  proves that it works.

A sum says that the file arrived whole, and whoever can change a release
page can change the sum on it. A signature says who made the file, as long
as you took the key from somewhere else. Keys of minisign, keys in PEM (what
cosign and openssl use) and keys of GnuPG are read. The last kind needs
GnuPG on the machine, which Debian and Ubuntu call `gpgv`. A signature of the
list of sums, such as `checksums.txt.sig` beside `checksums.txt`, is held
against that list, and the file against the sum in it.

Many makers sign without a key of their own, through Sigstore, and publish a
file that ends in `.sigstore.json`. What it names is who signed: mostly the
workflow on GitHub that built the release. In the place of the key goes the
word `sigstore` and that name, such as `sigstore
https://github.com/example/tool/.github/workflows/release.yml@refs/tags/*`,
where a star stands for the tag; for a signer that is not a workflow of
GitHub, the address of who vouches for it comes third. The agent checks the
signature, that Sigstore's authority issued the certificate, that both are in
Sigstore's public logs, and the name, and asks nobody for that. Sigstore's
own keys are part of the program, so when Sigstore changes them it takes a
newer patchbreech to check what was signed since.
Where a maker publishes no sum at all, the word `github` takes the one
GitHub keeps of each file of a release.

Twenty-two definitions are ready to use, and the form can begin with one: age,
the AWS CLI, the Bitwarden CLI, cloudflared, the GitHub CLI, gitleaks, helm,
k3s, k9s, kubectl, node_exporter, rclone, restic, runc, sops, Trivy,
Velociraptor and yq, all for Linux, and the driver of NVIDIA's GeForce cards
for Windows, in four: for a desktop or a laptop, and for the cards NVIDIA
still develops it for or the older ones. Look one over before you save it:
where the program is on your machines, and what has to be restarted
afterward, only you know. Give the driver a tag of the machines it is for. The
screen can go dark for a moment while it is installed.

New versions are then listed as updates of the kind `vendor-release`, and
the same jobs and policies install them. The program that was there is kept
until the new one has said its version and the proof has succeeded, and is
put back when either fails. An installer cannot be taken back in this way.
A program that is defined is no longer on the Not covered page.

An agent runs what a definition names, so it takes them only when it was
started with `--allow-scripts`, and only an account that may run scripts
makes them.

### Restarting a machine with virtual machines on it

VMware Workstation does not shut its virtual machines down when the machine
restarts: they lose their power, with whatever they were writing. So before
a job restarts such a machine the agent shuts each running one down from
inside and waits, up to fifteen minutes. If one stays up, the machine is
not restarted, those that had stopped are started again, and the job says
which it was. The same is done for the virtual machines of VirtualBox, and
for those libvirt runs on Linux. Hyper-V and Proxmox VE see to theirs
themselves.

After the restart the agent starts the ones it had stopped, and no others.
On Windows it waits until the machine has been up for five minutes with no
update being worked on: Windows can restart a second time by itself to
finish an update, and a virtual machine that is starting by then would lose
its power after all. Until then they are also kept from starting with the
machine. When the updates ask for another restart, it is made in that time.

When a job or a policy covers both a machine and virtual machines on it, and
restarts, they share one restart. The virtual machines install their updates
first and are not restarted. The machine they run on begins once they are
done, installs its own, and is restarted once if it or one of them needs it.
If one of them does not finish cleanly the machine still installs its
updates and is not restarted, which the activity record says. The portal
knows what runs where by the addresses of the network cards, and a device's
page shows it. A job whose order of tags puts the machine before its virtual
machines keeps to that order, and each is then restarted for itself.

The portal itself may be on one of them. The job's result is then kept, and
delivered when the portal is back. VMware Tools have to run in a virtual
machine of VMware for it to be shut down from inside. One of VirtualBox is
told by its power button, so its system has to be set to shut down for that,
and it is started again without a window.

### When a package has to be checked after it changes

Some updates install cleanly and break something all the same: one that
replaces a program you had put a newer version of in its place, or that
brings its own settings back. A **package check**, under Jobs, is for those.
It names a package, or a pattern for names, and a saved script that ends
with exit status 0 when all is as it should be. The script runs on a device
each time that package has become another version there, whatever changed
it: a job, a policy, the system's own updates or a person at the machine.
The portal sees that in the software the device reports, so a change made
outside patchbreech is checked after the device's next scan.

A second script can repair what does not hold. It runs when the first one
fails, and the first one then runs again. The Package checks page says where
each check holds, was repaired, or does not hold, the device's page shows
what the scripts said, and whoever asked to be told by mail when updating
needs attention is told of a check that does not hold. The agent has to have
been started with `--allow-scripts`.

### What is never to be installed

A policy has names of its own that it never installs. The **Held** page,
under Patches, is for a name that nothing is to install: no policy, no job
and no button. You give a name or a pattern such as `linux-image-*`, and
hold it on every device, on the devices with one tag, or on one device,
with a word on why if you like.

A name can also be held to the version of something else: an agent that must
not be newer than the server it reports to is held to that server's package,
or its container, on the device that runs it. The update is then installed
as far as the version over there and no further, and is let go by itself
once that device reports a newer one. Only the numbers of the two versions
are compared, and what cannot be compared is held. To have the server
updated first in the same run, give the job or the policy an order: tags,
first to last.

A held update stays in the device's list and on the Not covered page, with
the reason beside it, and is not counted as one that can be installed. It
is kept from coming in with something else as well. A hold takes effect at
once, for work that was queued before it too, and lasts until somebody
deletes it. It cannot go by a tag that a device has because of what is
pending there, since a hold changes that, and a tag that a hold goes by
cannot be deleted before the hold. What a hold does not stop is a person at
the machine, or a script you have a job run.

### Mail

The portal sends mail through a mail server you name on the Settings
page, under Mail: the server, its port, how the connection is protected,
the address mail is sent from, and the name to sign in with. The password
for that name is a secret, so it is given in a file when the portal
starts, as every secret is:

```sh
patchbreech portal --database-file /etc/patchbreech/database \
  --mail-password-file /etc/patchbreech/mail-password
```

A connection that carries the password is protected or it is not made.
"TLS from the first byte" is what a mail server offers on port 465;
"STARTTLS" is what it offers on port 587, and the portal gives up when a
server does not offer it, because someone in the middle could have taken
the offer out. Either way the server's certificate must be valid for its
name; for a server whose certificate comes from an authority of your own,
start the portal with `SSL_CERT_FILE` naming that authority's
certificate. "Nothing" is allowed only to a mail server on the same
machine as the portal.

"Send me a test message", at the foot of the Settings page, sends one to
your own account's address through the server as saved, and says what
the server answered. Mail is what a report set up with "Send me mail when
it is made" sends its owner, and what tells an account that asked for it
when updating stops somewhere (above). When a message cannot be sent the
report is made and kept all the same, and the Reports page says why no
mail went.

### Accounts and roles

The administrator token signs in as an admin and is how the first accounts
are made, under **Accounts**. After that each person signs in with their
own name and password, and the activity log records what each one did.

| Built-in role | May |
|---|---|
| viewer | Read everything but the logs, the settings and the accounts. |
| operator | Also send work to devices: check, install, run a saved script, restart, and make jobs and tags. |
| admin | Also write and delete scripts, add devices and end their access, read the logs, and manage settings, accounts and roles. |

Those three cannot be changed. Under **Roles** an administrator makes
others: a role is a name, a description and a level (no access, read, or
read and write) in each of seventeen areas, which are the ten an API key
takes (devices, installing, restarting, running saved scripts, jobs and
policies, the inventory, vulnerabilities, tags, the activity record, the
overview) and seven that only people have (reports, writing scripts, adding devices
and ending their access, the logs, settings, accounts and roles, and making
API keys of one's own). A page shows only what its reader may use, and a
form offers only what their role holds, saying in a line what was left out.
Nobody can make or change a role, or give an account one, that holds more
than their own. Deleting a role that accounts hold asks in the same step
which role they are given instead, and no change can leave the portal
without an account able to manage accounts and roles; the administrator
token remains the way in. A change to a role takes effect at each person's
next request, and their API keys narrow with it at once.

Writing scripts is for admins because a script runs as root on any device
that allows scripts; an operator can run the ones an admin has saved. The
role is checked on every request, so a change of role, or turning an
account off, takes effect at once and signs the account out. Nobody can
take away the rights of the account they are signed in with. Passwords
are at least 12 characters and are stored only as a salted PBKDF2
(HMAC-SHA256, 600,000 rounds) hash. Each account can add a second factor
under **Your account**: a six-digit time-based code from any authenticator
app, asked for with the password at sign-in. A code is accepted once. An
admin can turn an account's second factor off if its phone is lost. Keep the administrator token
somewhere safe for the day no account can sign in.

#### Single sign-on

People can sign in through your organization's identity providers instead
of typing a password here. A portal can have several, each speaking
OpenID Connect or SAML 2.0, and each is one more button on the sign-in
page. They are made on **Sign-in providers**, under Admin, which says of
each provider whether it can be used and gives the exact addresses to
hand the provider.

A provider that speaks **OpenID Connect** takes three steps:

1. **At the provider**, register the portal as a web application that
   signs people in with an authorization code. Its sign-in redirect
   address is the portal's own address followed by `/login/sso/<ID>/back`,
   where the ID is the short name you will give the provider here, such
   as `https://patchbreech.example.org/login/sso/okta/back`. The provider
   gives you a client ID and a client secret.
2. **Where the portal starts**, put the client secret in a file of its
   own, in a folder only the portal can read, and name the folder with
   `--sso-secrets`. A file is read at each sign-in and kept nowhere else,
   so a new secret takes no restart.
3. **On Sign-in providers**, add the provider: its ID, the name for its
   button, its issuer address exactly as the provider shows it, the
   client ID, and the name of the file that holds the secret.

A provider that speaks **SAML 2.0** takes two:

1. **At the provider**, add the portal as a SAML application. Its single
   sign-on address (the assertion consumer service) is the portal's
   address followed by `/login/sso/<ID>/acs`, and its audience (entity
   ID) is the portal's address followed by `/login/sso/<ID>/metadata`,
   which also serves the portal's own metadata for a provider that reads
   one. Set the name ID format to Persistent, with a value that never
   changes for a person, and have the assertion signed with RSA-SHA256.
2. **On Sign-in providers**, add the provider with the address of its
   metadata. The portal reads the provider's name, its sign-on address
   and its signing keys from there, and reads it again when the provider
   changes its key. A SAML provider needs no secret.

Each person then connects their own account once: they sign in with
their password, open **Your account** and press **Connect** beside the
provider, which takes them there and back. From then on that provider's
button signs them in. An account is tied to the provider's own lasting
identifier for the person (the `sub` of an ID token, the persistent name
of a SAML assertion) and never to an email address, because a provider
does not promise that an address is the person's own or that it stays
theirs; that is why nobody is connected for them. An account can be
connected to several providers.

The portal believes a provider only after checking its answer. For
OpenID Connect: the ID token's signature against the provider's
published keys (RS256), that it comes from the provider's issuer
address, is for this portal and nobody else, has not expired, and
answers the sign-in that this same browser began less than ten minutes
ago. For SAML: that the answer reports success, comes from the provider
its metadata names, is addressed to this portal and answers the request
this same browser began; that it holds exactly one assertion, signed
itself or held in a signed response (RSA with SHA-256), not expired and
made for this portal; and that the person is named in the persistent
format. The portal begins every sign-in itself: one begun at the
provider is refused. It asks a provider for nothing but who the person
is. When a sign-in is refused, the page says why, in words that say what
to change.

A person who signs in this way is not asked for the portal's own second
factor: the provider is where one is asked for. Passwords keep working
beside single sign-on, and the administrator token stays the way in when
a provider cannot be reached. Turning an account off here stops it
signing in every way; removing a person at a provider stops that button
and leaves their password, so turn the account off here as well.
Pointing a provider at another issuer or metadata address, or removing
it, ends every account's connection to it. Not there yet: accounts made
at a person's first sign-in, roles taken from a provider's groups, a
portal that takes no passwords at all, encrypted assertions, and signing
out at the provider.

OpenID Connect has been proved in a browser against two providers, with
an account connected and then signed in through each:

| Provider | Issuer address | What to know |
|----------|----------------|--------------|
| Okta | `https://<your org>.okta.com` | Register an OIDC web application with the grant Authorization Code, and assign it to the people who may sign in. A person Okta's own sign-in policy for the application turns away never reaches the portal: Okta shows them its own refusal. A policy that asks for a phishing-resistant method is met by Okta Verify on the computer that signs in, not by a phone. |
| Microsoft Entra ID | `https://login.microsoftonline.com/<tenant ID>/v2.0` | Register an application for this tenant only, with a redirect address of the kind Web, and make it a client secret; the client ID is the application (client) ID. The first time, Microsoft asks each person, or an administrator for everybody, to agree that the portal may see who they are. A client secret there ends on the day chosen when it was made: put the new one in its file. |

SAML 2.0 has been proved in a browser against a stand-in provider written
for the tests, which signs its answers as the standard says and also sends
every wrong answer the portal must refuse. It has not yet been tried
against a provider of somebody else's making.

### Devices that cannot run an agent

A router, a switch or an appliance is looked after by an agent on another
machine, which signs in to it over SSH the way an administrator would. Give
that agent a targets file:

```json
[
  {"name": "edge-router", "ssh": "root@192.0.2.1", "key": "/etc/patchbreech/router.key"},
  {"name": "backup-box", "ssh": "admin@192.0.2.20", "sudo": true, "allow_reboot": true}
]
```

```sh
patchbreech agent --targets /etc/patchbreech/targets.json
```

Each target appears in the portal as a device of its own, marked with the
agent that looks after it, with its own pending updates, tags, jobs and
history. Checking, installing and running scripts work on it as they do on
any device; the work is handed to the agent, which carries it out on the
target. Targets are scanned for apt, dnf, yum, zypper, pacman, apk, opkg
and pkg packages and for FreeBSD's base system; snap, flatpak and containers
need an agent on the machine itself.

| Field | Meaning |
|---|---|
| `name` | What the portal calls the device. |
| `ssh` | Where to sign in, as `user@host`. |
| `port` | SSH port, if not 22. |
| `key` | Private key file. Without it, the account's default key. |
| `sudo` | Run commands through `sudo -n`, for a login that is not root. |
| `allow_reboot` | Let the portal restart this device. The agent must also have been started with `--allow-reboot`. |

The login stays in that file on that agent. The portal is never told how a
target is reached, and a target has no secret of its own: it cannot speak
to the portal, only be spoken for by its agent.

### Machines with no direct way out

A gateway is a proxy that such machines reach the portal and their package
repositories through. It also keeps every package file it fetches over
plain HTTP, so a hundred machines installing the same update download it
once.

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
| `--cache` | `CACHE` | Directory for kept package files. |
| `--cache-size` | `CACHE_SIZE` | Most the cache may hold, in gigabytes. Default 20. The least recently used files go first. |
| `--clients` | `CLIENTS` | Networks whose machines may use the gateway. Default: this machine and the private ranges. |
| `--allow` | `ALLOW` | Destination domains to allow, separated by commas. Empty allows any public destination. |
| `--registries` | `REGISTRIES` | Container registries to mirror. Default `docker.io`, `ghcr.io`, `quay.io`, `registry.k8s.io`, `mcr.microsoft.com`, `gcr.io`; `none` turns the mirror off. |
| `--portal` | `PORTAL` | Address of the portal, the one private address the gateway will connect to. |

`GET /status` on the gateway's own address returns its counts as JSON:
requests served from the cache, files fetched and kept, bytes saved,
tunnels, refusals and the size of the cache, and the same for the registry
mirror under names starting `mirror_`.

**Container images.** The gateway is also a mirror for container
registries: the first machine to pull an image fetches its layers through
the gateway, and every machine after that gets them from the gateway. Set
Docker's `registry-mirrors` to `http://gateway.example:8481` (Docker mirrors
Docker Hub only), or give containerd a `hosts.toml` for each registry that
names the gateway with `capabilities = ["pull", "resolve"]`. Every layer and
manifest is kept by its digest and checked against it before it is kept and
again before it is served. A tag is still checked with the registry on every
pull and comes from the cache only when the registry says it is unchanged
or does not answer, and the log says which. A pull that carries a login of
its own is passed through and never kept. With `--allow`, list the
registries' download hosts too. Proved with Docker Hub and registry.k8s.io;
the other registries on the default list, and private images, are not yet.

What it does and does not do:

- **Kept:** package files fetched over plain HTTP (`.deb`, `.rpm`, `.apk`,
  `.ipk`, `.msu`, `.cab`, `.msi` and their relatives). A published package
  never changes, and the package manager checks each one against a signed
  index, so a kept copy cannot be passed off as something else.
- **Never kept:** indexes and release files, which change under the same
  name, and anything fetched through an HTTPS tunnel, which the gateway
  carries untouched and cannot read.
- **Repositories that are HTTPS only:** give the machine the repository's
  address on the gateway instead, `http://gateway.example:8481/mirror/`
  followed by the repository's host and path. The gateway fetches it over
  HTTPS itself, checking the certificate, and keeps the package files. For
  apt that is a line such as
  `deb http://gateway.example:8481/mirror/download.example.org/linux/debian stable main`.
  The machine still checks every package against the repository's signed
  index, so the gateway is not trusted for what the packages contain. A
  request that carries a login is passed on and never kept.
- **On Windows:** the agent gives winget its gateway as winget's own
  `--proxy` argument, for the machine's programs and for each person's.
  winget takes that argument only where it is allowed, so an agent with a
  gateway allows it for the machine as it starts, by Microsoft's policy
  `EnableWindowsPackageManagerProxyCommandLineOptions`, and takes that back
  when it has no gateway any more or is uninstalled. The policy sends
  nobody's own winget anywhere else. Where your own policies already say yes
  or no to it, that stays; with a no, winget goes out directly and the
  agent's log says so once. The agent hands Windows Update
  the gateway too, to no effect: Windows 10, Windows Server 2016 and later ignore a proxy
  handed to an update session, as Microsoft documents, so point the
  machine's own proxy setting at the gateway. The log says that once too.
- **Refused:** private, loopback and link-local destinations, so the
  gateway is no way into the network it sits on; tunnels to any port but
  443; and any client outside `--clients`. A name is checked against the
  very address that is then connected to.
- **The portal behind a shared proxy:** the portal's address is the one
  private destination allowed, and a reverse proxy may serve other sites
  from it. So a tunnel to that address is carried only if the connection's
  first message asks for the portal by name; any other site, and anything
  that is not an encrypted connection, is cut off.
- **Uses it today:** the agent's own traffic to the portal, its registry
  checks, apt, and winget once it is allowed to (above). Container images
  are pulled by the engine and Windows Update uses the system's own proxy
  setting, so point those at the gateway separately. Agentless devices fetch from wherever they
  already do.

### Vulnerabilities that attackers use

CISA, the United States' cybersecurity agency, publishes which
vulnerabilities are known to be exploited. The portal fetches that whole
list once a day, about 2 MB, and looks up in it what the devices' pending
updates fix; nothing about the devices is sent. What is on the list is
marked **exploited in the wild** and comes first on the Vulnerabilities
page, which has a filter for it, and is marked on the Patches page, on a
device's page, in the spreadsheet and in the API's answers.

A portal that cannot reach the internet marks nothing and says so in its
log once an hour. Give it a copy that you serve yourself with
`--exploited-list https://files.example.com/known.json` (or
`PATCHBREECH_EXPLOITED_LIST`), or turn it off with `--exploited-list none`.

## The API

Everything the pages show, and the everyday things they do, are also there
as JSON under `/api/v2`, for a dashboard, a monitoring check, a script or a
ticket system. A program signs in with a key that a person makes on their
own account page; the key acts as that person, with their role and under
their name in the record, and can be revoked there. A key never does more
than its owner's role holds, and an account whose role may not make API
keys has none that work.

A key is given a level in each area of the portal: no access, read, or read
and write. What it was not given it can neither read nor do. The areas are
devices and their pending updates, installing, restarting, running saved
scripts, jobs and policies, the inventory, vulnerabilities, tags, the
activity record and the overview. A key is for every device, for those
carrying chosen tags, or for devices chosen by name, and sees and acts on
nothing else: other devices answer as if they did not exist. It ends in 7,
30, 60 or 90 days, on a day of your choosing, or never, and the account page
marks one that is close to its end. Its permissions cannot be changed after
it is made: make another and revoke the old one. It never does more than
its owner's role allows at the moment of each request, a refused request
says in a sentence which permission and level the key lacks, and
`GET /api/v2` tells a key what it holds. A key made before this model keeps
doing exactly what it could.

```sh
curl -s -H "Authorization: Bearer $KEY" https://portal.example/api/v2/overview
curl -s -H "Authorization: Bearer $KEY" -d '{"updates":"security","only":"routine"}' \
  https://portal.example/api/v2/devices/$ID/install
```

`docs/API.md` has every path, field and status. Accounts, settings, scripts
and deleting are not in the API: a person does those on a page.
