# Tests

What is tested, and how to run each test.

```sh
go vet ./... && go test ./...

# Updates and rollbacks against throwaway containers on a real engine:
go build -o /tmp/patchbreech ./cmd/patchbreech && sh tests/live.sh /tmp/patchbreech

# The scheduler health check against live, stale and missing heartbeats:
sh tests/health.sh /tmp/patchbreech

# The portal and an agent end to end, on a loopback port:
sh tests/portal.sh /tmp/patchbreech

# Jobs from the portal carried out by an agent on a throwaway old machine:
sh tests/control.sh /tmp/patchbreech

# An agent looking after another test machine over SSH (upgrades one package there):
sh tests/agentless.sh /tmp/patchbreech user@test-machine /path/to/key

# Accounts and roles: what each role may and may not do:
sh tests/accounts.sh /tmp/patchbreech

# Roles: making, changing and deleting them, and what each then may do:
sh tests/roles.sh /tmp/patchbreech

# Logging: what each log holds, what the portal shows, and that no secret is in any:
sh tests/logging.sh /tmp/patchbreech
sh tests/webhooks.sh /tmp/patchbreech

# Who is told of a job, goals with a date, device lists and co-owners:
sh tests/portal-tells.sh /tmp/patchbreech

# The container updater telling somebody: a stand-in for every service and two
# throwaway containers (needs a container engine, openssl and python3):
sh tests/tell.sh /tmp/patchbreech

# Containers of Podman, of a Docker Swarm and of a Kubernetes cluster, each on a
# throwaway machine that has it:
sh tests/podman.sh /tmp/patchbreech
sh tests/swarm.sh /tmp/patchbreech
sh tests/kube.sh /tmp/patchbreech /path/to/kubeconfig registry:port

# Programs that pipx, npm, gem and pip installed for a person, in a throwaway
# container:
sh tests/toolchains.sh /tmp/patchbreech
# And uv, go, cargo, rustup and pip, each fetched from its maker:
sh tests/toolchains-more.sh /tmp/patchbreech

# AppImage programs, VSCodium's extensions, a Nix profile and a project's lockfile,
# and ClamAV's, Suricata's and Pi-hole's data, each in throwaway containers:
sh tests/programs-more.sh /tmp/patchbreech
sh tests/guix-profile.sh /tmp/patchbreech     # about an hour: the person's guix pull
sh tests/security-data.sh /tmp/patchbreech

# patchbreech Personal on a throwaway Mac with Homebrew (GitHub runs it on two,
# .github/workflows/macos.yml):
sh tests/mac.sh /tmp/patchbreech

# Accounts made, changed and removed by an identity provider (SCIM 2.0):
sh tests/scim.sh /tmp/patchbreech

# The packages of one of the other systems, each run as root ON a throwaway
# machine of that system, with the program built for it. What is named after
# the program is written at the top of each script.
sh tests/system-openbsd.sh /tmp/patchbreech NAME
sh tests/system-netbsd.sh /tmp/patchbreech NAME OLD
sh tests/system-dragonfly.sh /tmp/patchbreech NAME OLD
sh tests/system-void.sh /tmp/patchbreech NAME OLD
sh tests/system-gentoo.sh /tmp/patchbreech category/NAME OLD
sh tests/system-slackware.sh /tmp/patchbreech NAME OLD
sh tests/system-openmandriva.sh /tmp/patchbreech NAME OLD
sh tests/system-xcp-ng.sh /tmp/patchbreech NAME OLD
# These update the whole machine, which has to be behind already:
sh tests/system-openbsd-base.sh /tmp/patchbreech
sh tests/system-nixos.sh /tmp/patchbreech
sh tests/system-guix.sh /tmp/patchbreech
sh tests/system-illumos.sh /tmp/patchbreech

# The update of an OPNsense, a pfSense or a TrueNAS, which an agent on this machine
# looks after over SSH. The device is throwaway, behind already, and restarted:
sh tests/appliance.sh /tmp/patchbreech root@test-machine opnsense firmware

# The Tab key, pressed in a terminal in each of bash, zsh and fish the machine has
# (PowerShell: tests/completion.ps1, on Windows):
sh tests/completion.sh /tmp/patchbreech

# The setup as a file, applied by Ansible and by OpenTofu or Terraform
# (needs ansible-playbook, and tofu or terraform):
sh tests/setup-modules.sh /tmp/patchbreech

# Settings: every value checked, in force at once, recorded, and handed to agents:
sh tests/settings.sh /tmp/patchbreech

# Mail: a test message and a report's mail to real mail servers in throwaway
# containers, protected, signed in, and never in the clear
# (needs a container engine and openssl):
sh tests/mail.sh /tmp/patchbreech

# What installing takes: the marks, the filters, the tags and the job setting:
sh tests/impact.sh /tmp/patchbreech

# Policies: what is refused, what one would do now, what a device is sent:
sh tests/policies.sh /tmp/patchbreech

# Inventory: devices as assets and their software, search and spreadsheets:
sh tests/inventory.sh /tmp/patchbreech

# Vulnerabilities: the page, its filters and spreadsheet, the overview and the API:
sh tests/vulnerabilities.sh /tmp/patchbreech

# Deadlines for security fixes, and how long they took:
sh tests/deadlines.sh /tmp/patchbreech

# Containers: a real scan of four throwaway containers, the page, its filters
# and its spreadsheet (needs a container engine):
sh tests/containers.sh /tmp/patchbreech
sh tests/tags.sh /tmp/patchbreech
sh tests/around.sh /tmp/patchbreech   # containers that need each other, commands, its own container
sh tests/rebuild.sh /tmp/patchbreech   # needs Docker Compose too
sh tests/engine.sh /tmp/patchbreech    # a registry with a password and a second engine over TLS
sh tests/ask.sh /tmp/patchbreech       # the container updater answering requests over HTTP
sh tests/openwrt.sh /tmp/patchbreech   # new releases on an emulated router, needs QEMU
sh tests/openwrt-service.sh /tmp/patchbreech   # the agent as a service of that router
sh tests/compose.sh /tmp/patchbreech   # the portal and its database in Docker, from tools/docker
sh tests/inside-updates.sh /tmp/patchbreech   # what is out of date inside images
sh tests/in-place.sh /tmp/patchbreech         # the packages inside a running container, patched there
sh tests/anywhere.sh /tmp/patchbreech         # flatpak and containers on seven Linux systems
sh tests/self.sh /tmp/patchbreech   # an agent updated from its own portal, needs sudo
sh tests/two.sh /tmp/patchbreech   # limits, order, package checks, vendor releases, Git

# What needs a real browser, such as placing a profile picture or signing
# in through a stand-in identity provider on another site, on another
# machine's loopback address through an SSH tunnel:
sh tests/browser/run.sh you@a-test-machine ~/.ssh/key /path/to/python-with-playwright

# The API: keys, what each role's key may read and do, and what never comes back:
sh tests/api.sh /tmp/patchbreech

# The server for AI assistants, talked to as an assistant does, against a
# portal: what each kind of key sees, does and is refused:
sh tests/mcp.sh /tmp/patchbreech

# The gateway: caching, refusals and an agent reaching a portal through it:
sh tests/gateway.sh /tmp/patchbreech

# The gateway's registry mirror: real images pulled through it, twice:
sh tests/mirror.sh /tmp/patchbreech

# The agent handing its gateway to Docker; only on a throwaway machine, whose
# Docker settings it changes and puts back:
sudo sh tests/engine-gateway.sh /tmp/patchbreech

# Every test that starts a portal needs a PostgreSQL server it may make
# databases on, named in PATCHBREECH_TEST_DATABASE (tests/database.sh says how).

# The store: one portal to a database, a folder of files read in, the database
# gone under load and back, a backup restored, a portal killed outright:
sh tests/storage.sh /tmp/patchbreech

# The database's server: TLS, stopped under load, and cut off for a minute
# (needs a container engine, and sudo for the last part):
sh tests/dbserver.sh /tmp/patchbreech

# Speed: every page and API answer against a time limit, with 200 devices:
sh tests/speed.sh /tmp/patchbreech

# What a fleet costs: memory, database, every page's time and the start,
# measured with as many made-up devices as you say (2000 unless you do):
sh tests/scale.sh /tmp/patchbreech 5000

# The PostgreSQL client, against real servers in throwaway containers
# (build the test program first: go test -c -o postgres.test ./internal/postgres):
sh tests/postgres.sh ./postgres.test

# Roll-out: which device is given work, which is held back, and what
# happens to the rest when one fails:
sh tests/rollout.sh /tmp/patchbreech

# Reports, End of support and Software rules: made on a schedule, kept,
# handed out, and who may:
sh tests/reports.sh /tmp/patchbreech

# What a job records when a package's install script fails, with real apt
# (on a throwaway Debian or Ubuntu machine, as a user who may use sudo):
sh tests/outcome.sh /tmp/patchbreech

# The same question for each kind of package manager, through a real agent
# and a portal that is somewhere else (on a throwaway machine, as root; the
# script's header says what PB, URL, TOKEN and JAR are):
sh tests/outcome-kinds.sh apt    # or dnf, zypper, apk, pkg, pacman

# A portal handing out its own program, and one line installing an agent
# from it (on a throwaway machine kept by systemd, OpenRC or FreeBSD's rc.d):
sh tests/handout.sh /tmp/patchbreech systemd

# "patchbreech install gateway" as a service that is made, started, brought
# back after it is killed, and gone after "uninstall" (the same machines):
sh tests/install-service.sh /tmp/patchbreech systemd

# "patchbreech install home": the service, its page, the commands beside it, the tools for an assistant, the routes with the key, one
# real update, an uninstall, and gone again (on a throwaway Linux machine with
# systemd and something to update):
sh tests/home.sh /tmp/patchbreech

# The Linux package of the agent, which tools/packages.sh builds: installed,
# replaced by a newer one, removed (on a throwaway machine with systemd):
sh tests/package.sh /tmp/patchbreech deb <package> <newer package>

# The package of patchbreech Personal: installed for whoever installs it, not
# beside an agent nor an agent beside it, replaced, removed and installed again
# (on a throwaway machine with no patchbreech on it, as a user who may use sudo):
sh tests/package-personal.sh deb <package> <newer package> <managed package>

# The repository of those packages, which tools/repository.sh makes: plain,
# signed, and with a changed index or package refused:
sh tests/repository.sh deb <package> <newer package>

# Each Linux family: a real update installed on a throwaway old machine.
# Needs a statically linked binary (CGO_ENABLED=0 go build ...):
sh tests/families.sh /tmp/patchbreech
```
