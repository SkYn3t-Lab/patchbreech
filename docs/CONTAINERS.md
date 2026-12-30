# Updating containers

patchbreech keeps your containers up to date. A *container* is a program that
Docker or Podman runs from a packaged copy called an *image*. When a newer image
is published, patchbreech downloads it and makes the container again from it,
with your settings.

This manual is for using patchbreech for containers alone, on one machine. You
don't need anything else: one program, run once or left running. patchbreech
also has a website for looking after many machines, called the *portal*, and a
version for home computers,
[patchbreech Personal](HOME.md). Both update containers the same way. If you
used Watchtower before, see [Coming from Watchtower](#coming-from-watchtower).

## Running the container updater

```sh

# See what would change, and change nothing:
./patchbreech --run-once --monitor-only

# Prove that every container would be rebuilt faithfully. For each one it
# creates the replacement, never starts it, compares the two and removes it:
./patchbreech --preflight

# Check every night at 05:00 and remove superseded images:
./patchbreech --schedule "0 0 5 * * *" --cleanup
```

The six fields of `--schedule` are second, minute, hour, day of the month, month
and day of the week.

patchbreech needs to talk to the *engine*, the Docker or Podman service that runs
your containers. It uses the one on this machine, through
`/var/run/docker.sock`. [Reaching engines](#reaching-engines) says how to name
another.

You can also run patchbreech itself as a container:

```sh
docker run -d --name patchbreech \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -e TZ=America/New_York \
  ghcr.io/skyn3t-lab/patchbreech --schedule "0 0 5 * * *" --cleanup
```

The image `ghcr.io/skyn3t-lab/patchbreech` is for amd64 and arm64 machines.
GitHub builds it for each release. It is published under the version number, such
as `:26.12.10`, and the newest is also `:latest`. To make the same image from the
source code, run `docker build -t patchbreech .`.

The image holds the program, a list of trusted certificates and, in `/programs`,
the program built for each system (a portal hands these out). It has a health
check, `patchbreech --health-check`. It fails when the part that waits for the
next run has stopped, or a run that was due has not started.

## What the container updater does

- It asks the registry (the server that holds the images) whether the image has
  changed under the same name, and downloads it only then.
- It makes the container again from the new image with the same settings:
  environment variables, mounts, networks and fixed addresses, limits, restart
  policy and labels. Volumes without a name are kept, with their data.
- It keeps the old container, renamed, until the new one has proved itself. A new
  container with a health check has to become healthy. One without has to stay
  up for a short time (`--settle`, 10 seconds). If the new one cannot be created
  or started, fails its health check, stops or keeps restarting, the old one is
  put back and started again. If a health check still has no result after the
  longest time it could take (at most `--health-timeout`), the new container
  stays and the log warns you. A container that was already unhealthy before the
  update only has to stay up.
- It updates containers in the right order. A container that needs another one is
  updated after it, and restarted with it where that is needed. See
  [Containers that need each other](#containers-that-need-each-other).
- It tells you when it cannot update something: an image pinned to one exact
  version, an image built by hand, or a container started from an image ID.
- It builds an image again that Docker Compose built on your machine, when the
  image it starts from has changed. See
  [Images built on the machine](#images-built-on-the-machine).
- It can work with engines on other machines and with private registries. See
  [Reaching engines](#reaching-engines) and
  [Reaching registries](#reaching-registries).
- It can wait until a new image is some days old, and stop downloading when
  images take too much disk space. See [Holding updates back](#holding-updates-back).

## Settings

Each setting is an option you type after the program's name. You can also give it
as an environment variable named `PATCHBREECH_` followed by the name in the
second column, which is handy when patchbreech runs as a container. The
variables that begin with `DOCKER_` are Docker's own and keep their names.

| Flag | Variable | Meaning |
|---|---|---|
| `--run-once` | `RUN_ONCE` | Check once and exit. The exit status is 1 if any update failed. |
| `--schedule` | `SCHEDULE` | Six-field cron expression: second minute hour day month weekday. |
| `--interval` | `POLL_INTERVAL` | Seconds between checks when no schedule is set. Default 86400. |
| `--cleanup` | `CLEANUP` | Remove the old image after a successful update. |
| `--monitor-only` | `MONITOR_ONLY` | Report available updates without applying them. |
| `--no-pull` | `NO_PULL` | Never contact a registry; act only on images already on the host. |
| `--label-enable` | `LABEL_ENABLE` | Only touch containers labeled `enable=true`. |
| `--scope` | `SCOPE` | Only touch containers labeled with this scope. `none` means containers without a scope, which is also the default. |
| `--label-take-precedence` | `LABEL_TAKE_PRECEDENCE` | Let a container's own `monitor-only` and `no-pull` labels win over these options. Without it, either one is enough. |
| `--disable-containers` | `DISABLE_CONTAINERS` | Containers to leave alone, separated by commas or spaces. |
| `--enable-containers-by-label` | `ENABLE_CONTAINERS_BY_LABEL` | Only update containers that have one of these labels, such as `team=web`. |
| `--disable-containers-by-label` | `DISABLE_CONTAINERS_BY_LABEL` | Leave containers with one of these labels alone. |
| `--monitor-image-names` | `MONITOR_IMAGE_NAMES` | Only update containers that use one of these images, written with the tag: `nginx:latest`. |
| `--skip-image-names` | `SKIP_IMAGE_NAMES` | Leave containers that use one of these images alone. |
| `--include-stopped` | `INCLUDE_STOPPED` | Also update created and exited containers. |
| `--revive-stopped` | `REVIVE_STOPPED` | Start a stopped container after updating it. Needs `--include-stopped`. |
| `--no-restart` | `NO_RESTART` | Create the new container but don't start it, for when something else, such as systemd, starts your containers. |
| `--remove-volumes` | `REMOVE_VOLUMES` | Delete a container's anonymous volumes, **and the data in them**, when it is updated. Without it, the new container keeps them. |
| `--host-pre-update` | `HOST_PRE_UPDATE` | A program on this machine to run before each update. See "Running commands around an update". |
| `--host-post-update` | `HOST_POST_UPDATE` | A program on this machine to run after each update. |
| `--include-restarting` | `INCLUDE_RESTARTING` | Also update restarting containers. |
| `--stop-timeout` | `TIMEOUT` | Seconds to wait for a container to stop. Default 10. |
| `--preflight` | | Build, compare and discard the replacement of every selected container without starting it. Prints the names of any settings that would differ, never their values. Exit status 1 if any differ. |
| `--health-check` | | Exit 0 if a running patchbreech's scheduler is alive, 1 if not. |
| `--settle` | `SETTLE` | Seconds a new container without a health check must stay up before the old one is discarded. Default 10. |
| `--health-timeout` | `HEALTH_TIMEOUT` | Longest wait, in seconds, for a new container's health check. Default 300. |
| `--host` | `DOCKER_HOST` | Address of the engine. May be given more than once. See "Reaching engines". |
| `--podman-users` | `PODMAN_USERS` | Look after every Podman engine on this machine whose socket is on: root's and each person's. See "Podman". |
| `--kubernetes` | `KUBERNETES` | Look after the Kubernetes cluster this program runs in, with its pod's service account. See "Kubernetes". |
| `--kubeconfig` | `KUBECONFIG` | Look after the Kubernetes cluster that this kubeconfig file leads to. The variable is `PATCHBREECH_KUBECONFIG`; the plain `KUBECONFIG` is not read. |
| `--kube-context` | `KUBE_CONTEXT` | The context of the kubeconfig file to use instead of its current one. |
| `--kube-namespace` | `KUBE_NAMESPACE` | Look only at this namespace. May be given more than once, or with commas. Without it, all of them. |
| `--kube-update` | `KUBE_UPDATE` | Change Kubernetes workloads that ask for it. Without it they are only reported. |
| `--api-version` | `DOCKER_API_VERSION` | Speak this version of the engine's API, such as `1.44`. Without it the newest the engine offers is used, and also when the engine refuses the one given. |
| `--tls-verify` | `DOCKER_TLS_VERIFY` | Reach a `tcp://` engine over TLS and check its certificate. As with Docker, any value of the variable turns it on. |
| `--cert-path` | `DOCKER_CERT_PATH` | Folder with `ca.pem`, `cert.pem` and `key.pem` for the engine. Default: Docker's own folder, `~/.docker`. |
| `--insecure-engine` | `INSECURE_ENGINE` | Allow an engine on another machine over TCP without encryption. |
| `--cpu-copy-mode` | `CPU_COPY_MODE` | Which processor limits a new container is given: `auto` (the default), `full` or `none`. |
| `--disable-memory-swappiness` | `DISABLE_MEMORY_SWAPPINESS` | Do not set the memory swappiness on a new container. |
| `--registry-user-file` | `REGISTRY_USER_FILE` | File holding the user name for one registry. |
| `--registry-password-file` | `REGISTRY_PASSWORD_FILE` | File holding the password or access token for it. |
| `--registry-host` | `REGISTRY_HOST` | The registry that user name and password are for. Default `docker.io`. |
| `--registry-certs` | `REGISTRY_CERTS` | Folder of certificates for registries. Default `/etc/docker/certs.d`. |
| `--registry-tls-min` | `REGISTRY_TLS_MIN` | Oldest TLS version accepted from a registry: `1.0`, `1.1`, `1.2` (the default) or `1.3`. |
| `--registry-unverified` | `REGISTRY_UNVERIFIED` | Registries whose certificate is not checked, separated by commas, such as `registry.example.com:5000`. |
| `--registry-plain` | `REGISTRY_PLAIN` | Registries that speak HTTP without encryption, separated by commas. |
| `--warn-on-head-failure` | `WARN_ON_HEAD_FAILURE` | When to warn that a registry did not answer the cheap question (HEAD): `auto` (the default, for Docker Hub and GitHub), `always` or `never`. |
| `--min-age` | `MIN_AGE` | Take a new image only when it is this old, such as `24h`, `3d` or `1w`. |
| `--disk-max` | `DISK_MAX` | Pull nothing once images take this much, such as `40GB`. |
| `--disk-warn` | `DISK_WARN` | Warn once images take this much: a size, or a part of `--disk-max` such as `80%`. |

To limit a run to some containers, write their names after the options.

Container and image names can be patterns (regular expressions). A pattern has to
match the whole name: `web-.*` matches `web-1` and `web-shop`, and `web` matches only
`web`.

## Telling somebody

patchbreech can send you a message after it has run, saying which containers it
updated, which have an update waiting and which failed. It can send to chat
services, to your phone, by mail, to a web address or to a program of your own.

Each place to send to is written as one line called an *address*. Watchtower uses
the same form, so an address you already have for Watchtower works here. For
example, `ntfy://ntfy.sh/my-updates` sends to the topic `my-updates` on the
ntfy.sh service. An address usually holds a password or a token, so put the
addresses in a file that only you can read, one on each line (lines that begin
with `#` are ignored), and name that file:

```sh
./patchbreech --schedule "0 0 5 * * *" --notify-file /run/secrets/notify
```

patchbreech refuses an address typed directly into the command, because other
users of the machine could read it there. It never prints an address; its log
names only the service. If a service cannot be reached, or answers that it is
busy, patchbreech tries twice more. When one service fails, the others still
get the message and the updates carry on.

| Service | Address |
|---|---|
| Discord | `discord://TOKEN@WEBHOOK_ID` |
| Slack | `slack://hook:A-B-C@webhook`, or `slack://xoxb:TOKEN@CHANNEL_ID` |
| Microsoft Teams | `teams://?host=WORKFLOW_URL` (percent-encoded) |
| Telegram | `telegram://TOKEN@telegram?chats=CHAT` |
| Matrix | `matrix://USER:PASSWORD@host/?rooms=ROOM`, or `matrix://:TOKEN@host/` |
| ntfy | `ntfy://host/TOPIC` |
| Gotify | `gotify://host/TOKEN` |
| Pushover | `pushover://shoutrrr:API_TOKEN@USER_KEY/` |
| Signal, through its REST bridge | `signal://host:port/SENDER/RECIPIENT` |
| Mail | `smtp://USER:PASSWORD@host:587/?fromaddress=A&toaddresses=B` |
| Any web address | `generic://host/path`, `generic+https://host/path` |
| MQTT | `mqtt://host/TOPIC`, `mqtts://host/TOPIC` |
| A program of your own | `script:///path/to/program`, with the message on its standard input |

Settings that follow a `?` in an address work as the Watchtower documentation
describes them. For example, `disabletls=yes` sends without encryption, and
`skiptlsverify=yes` accepts a certificate that cannot be checked. A setting
patchbreech does not support is named in the log when it starts. Four things
are not supported: signing in to a mail server with OAuth2, Matrix messages
written in Markdown, MQTT over WebSocket, and Pushover's end-to-end encryption
(patchbreech refuses an address that asks for it, so that nothing is sent
unencrypted by mistake). Web services are reached through your proxy when
`HTTPS_PROXY` is set.

Each flag can also be given as an environment variable, `PATCHBREECH_` followed
by the name in the second column.

| Flag | Variable | Meaning |
|---|---|---|
| `--notify-file` | `NOTIFY_FILE` | The file that lists the addresses to send to. |
| `--notify-when` | `NOTIFY_WHEN` | Which runs send a message. `changes` (the default) sends when something was updated, is waiting or failed; `always` after every run; `failures` only when something failed. |
| `--notify-each` | `NOTIFY_EACH` | Send a separate message for each container, not one for the whole run. |
| `--notify-template` | `NOTIFY_TEMPLATE` | A file that says how the message is worded (see "Templates" below). |
| `--notify-title-tag` | `NOTIFY_TITLE_TAG` | A word put at the start of the title, such as `home`, to tell several machines apart. |
| `--notify-hostname` | `NOTIFY_HOSTNAME` | The machine name to show in the title, instead of the system's own. |
| `--notify-skip-title` | `NOTIFY_SKIP_TITLE` | Send messages without a title. |
| `--notify-delay` | `NOTIFY_DELAY` | How many seconds to wait after a run before sending, at most 3600 (an hour). |
| `--notify-no-startup` | `NOTIFY_NO_STARTUP` | Do not send the message that says the scheduled updater has started. That message is never sent for a single run (`--run-once`) or with `--notify-when failures`. |
| `--porcelain` | `PORCELAIN` | Also print each run's result for another program to read: `v1` (one line for each container) or `json`. The result goes to standard output and the log to standard error. |
| `--log-format` | `LOG_FORMAT` | How log lines are written: `text` or `json`. |

### Templates

To word the message yourself, write a template in the format of Go's
`text/template` package and name its file with `--notify-template`. For example,
this one lists what was updated:
```
{{range .Report.Updated}}{{.Name}} is now on a newer {{.ImageName}}
{{end}}
```

A template can use `.Title`, `.Host` (the machine's name) and `.Report`.
`.Report` holds these lists of containers: `.Scanned` (all that were checked),
`.Updated`, `.Failed`, `.Skipped`, `.Stale` (an update is waiting) and `.Fresh`
(already up to date). Each container has `.Name`, `.ImageName`,
`.CurrentImageID.ShortID`, `.LatestImageID.ShortID`, `.State`, `.Error` (why it
failed or was skipped) and `.Changelog`. The functions `ToUpper`, `ToLower`,
`Title`, `ToJSON`, `HasKey` and `FormatDiskSpace` are available. When a
template produces no text, no message is sent.

`.Changelog` is a web address for the release notes. It comes from the
container's `patchbreech.changelog-url` label (or Watchtower's label of that
name), or else from what the image says about itself in
`org.opencontainers.image.url`, `.documentation` or `.source` (for a GitHub
source, its releases page).

### Moving your Watchtower notification settings

The first column lists Watchtower's environment variables without the
`WATCHTOWER_` at their start.

| Watchtower | patchbreech |
|---|---|
| `NOTIFICATION_URL` | `--notify-file`, one address a line |
| `NOTIFICATION_TEMPLATE`, `NOTIFICATION_TEMPLATE_FILE` | `--notify-template`, a file. A template written for Watchtower's report mode works; one that goes through log lines does not, because patchbreech's message holds no log lines |
| `NOTIFICATION_REPORT` | Not needed: a message is always built from the run's report |
| `NOTIFICATIONS_LEVEL` | `--notify-when` |
| `NOTIFICATIONS_HOSTNAME`, `NOTIFICATIONS_DELAY` | `--notify-hostname`, `--notify-delay` |
| `NOTIFICATION_TITLE_TAG`, `NOTIFICATION_SKIP_TITLE` | `--notify-title-tag`, `--notify-skip-title` |
| `NOTIFICATION_SPLIT_BY_CONTAINER` | `--notify-each` |
| `NO_STARTUP_MESSAGE` | `--notify-no-startup` |
| `PORCELAIN`, `LOG_FORMAT` | `--porcelain`, `--log-format` |

Watchtower's older settings are read as they are, under their own names, when
`WATCHTOWER_NOTIFICATIONS` names `email`, `slack`, `msteams` or `gotify`: for
mail `WATCHTOWER_NOTIFICATION_EMAIL_FROM`, `_TO`, `_SERVER`, `_SERVER_PORT`,
`_SERVER_USER`, `_SERVER_PASSWORD`, `_SERVER_TLS_SKIP_VERIFY` and
`_SUBJECTTAG`; `WATCHTOWER_NOTIFICATION_SLACK_HOOK_URL`, `_IDENTIFIER` and
`_ICON_EMOJI`; `WATCHTOWER_NOTIFICATION_MSTEAMS_HOOK_URL`; and
`WATCHTOWER_NOTIFICATION_GOTIFY_URL`, `_TOKEN` and `_TLS_SKIP_VERIFY`. A
password, token or hook may be the path of a file that holds it, which is
better than the value itself in the environment.

## Labels

You can put *labels*, short `name=value` notes, on the containers you want to
treat differently. Write each name as `patchbreech.<name>`.

If you used Watchtower before, you can keep its labels: patchbreech also reads
`com.centurylinklabs.watchtower.<name>`. If a container has both, the
`patchbreech` one counts.

| Label | Meaning |
|---|---|
| `enable=false` | Never touch this container. |
| `enable=true` | Touch this container when `--label-enable` is set. |
| `monitor-only=true` | Report an available update for this container but do not apply it. |
| `no-pull=true` | Never download an image for this container. It is only updated when a newer image is already on the machine. |
| `scope=<name>` | This container belongs to the instance started with `--scope <name>`, and to no other. |
| `depends-on=<names>` | This container needs these other containers. |
| `stop-signal=<signal>` | Stop the container with this signal, such as `SIGHUP`. |
| `ready=<check>` | How to tell that the new container works. |
| `copy-file=<paths>` | Files inside the container to copy into the new one. |
| `lifecycle.pre-update=<command>` and similar | Commands to run around an update. |
| `refresh-pin=true` | The image is pinned with `@sha256:...`: update the pin when its tag has a newer image. |
| `min-age=<age>` | Wait until the new image is this old before taking it, such as `3d`. `0` means do not wait, whatever `--min-age` says. |
| `follow=<line>` | Move this container from one version tag to the next, no further than the line: `1.30` for 1.30.1 to 1.30.2, `1` for 1.30.1 to 1.31.0, `any` for no limit. |

### Containers that need each other

Some containers can't work without another one. patchbreech stops them first,
updates the container they need, and then starts them again. If anything goes
wrong, all of them are put back as they were.

It finds these on its own:

- Compose services with `depends_on`. They are updated in that order, and
  restarted if the entry says `restart: true`.
- Containers that share another container's network (`network_mode:
  "service:vpn"`), such as a downloader behind a VPN container. They have to be
  created again whenever the other one is.
- Containers connected with Docker's old `--link` option.

For anything else, say it with a label, using the other container's name:
`patchbreech.depends-on=database,cache`.

If a container that would have to be created again is excluded from updates, the
container it needs isn't updated either, and patchbreech tells you why.

### Checking that a new container works

A container with a health check is kept only if it becomes healthy. You can also
name a check of your own, which is most useful for a container without a health
check:

| Label | The new container is kept once |
|---|---|
| `patchbreech.ready=http://:8080/health` | that address answers without an error |
| `patchbreech.ready=tcp://:5432` | something accepts connections on that port |
| `patchbreech.ready=redis-cli ping` | the command succeeds inside the container |

If that doesn't happen within `--health-timeout`, the old container is put back.
For the first two, patchbreech has to be able to reach the container over the
network.

### Running commands around an update

A container can have its own commands, for example to save its data before it is
stopped. They run inside the container, with `sh`:

| Label | When it runs |
|---|---|
| `lifecycle.pre-check` | before patchbreech looks for updates |
| `lifecycle.pre-update` | before this container is updated |
| `lifecycle.post-update` | after the new container has started and works |
| `lifecycle.post-check` | when all containers are done |

If the `pre-update` command fails, the container isn't updated. If it ends with exit
status 75, the update is postponed to the next run. The other three can't stop an
update; a failure is only written to the log.

A command may take one minute. To allow more, set its limit in minutes, such as
`lifecycle.pre-update-timeout=10`; `0` means no limit. `lifecycle.uid` and
`lifecycle.gid` choose the user it runs as. The command can read about its container
in the variable `PATCHBREECH_CONTAINER` (JSON; also available as `WT_CONTAINER`).

`--host-pre-update` and `--host-post-update` run a program on the machine itself
before and after every update, for example to take a snapshot. The same exit
statuses count. It gets `PATCHBREECH_NAME`, `PATCHBREECH_IMAGE`, `PATCHBREECH_ID` and
`PATCHBREECH_WHEN` (`before` or `after`), and may take up to an hour.

### Files inside a container

Volumes and mounted files stay when a container is updated. A file that exists only
inside the container is lost. Compose `configs` written with `content:` or
`environment:` are such files. Name them, and they are copied into the new container:
`patchbreech.copy-file=/etc/app/config.yml,/etc/app/extra.conf`. Each can be up to
1 MiB.

### When patchbreech runs in a container itself

It updates its own container last. To do that, it starts a second, temporary
container from the new image (it runs with `--replace-container`), which replaces the
first one and then disappears. If the new version doesn't start, the old one is put
back. With `--run-once` it leaves its own
container alone.

### Following version tags

A container started from `nginx:1.30.1` never has an update by its tag,
because that tag always names the same version. With the label
`patchbreech.follow` it moves to the newest tag of the line that is of the
same sort: with as many numbers and the same words after them, so that
`1.30.1-alpine` goes to `1.30.4-alpine` and never to `1.30.5-rc1`, and that
has an image for the machine. It never goes back.

Docker Compose goes by its file, and would take the container back to the
old tag. So the new tag is written there, into the `image:` of the service
or into the project's `.env` when the tag is a variable, once the new
container has stayed up or passed its health check. Nothing else in the
file changes. When the file cannot be changed, or says something other than
what runs, the update is listed with the reason and not done. If you run
patchbreech itself in a container, mount the folder of the compose file
into it at the same path, or it cannot be read. The next `docker compose up`
makes such a container once more, on the same new version.

### Images pinned to an exact version

An image written as `nginx:1.30@sha256:4f5c...` always stays the same, even when the
tag `1.30` gets a security fix. patchbreech reports such a container as pinned and
doesn't touch it. With the label `patchbreech.refresh-pin=true`, it asks the registry
what the tag points to now, updates the container to it, and writes the new pin into
the Compose file. If the file can't be changed, nothing is updated and the reason is
reported.

### Images built on the machine

No registry has an image that was built on the machine, so what is followed
is the image it is built on: the one the last stage of its Dockerfile begins
from. When the registry has a newer one under that name, the container is
listed, and an update has Compose build its service on the newer one and
replaces the container as any other. When the build fails, nothing changes.
When the new container does not stay up or fails its health check, the old
one comes back and the image's name goes back to the image it had.

This takes Docker Compose on the machine, and the Compose file and the
Dockerfile where they were when the container was made. An image built by
hand, from nothing (`FROM scratch`) or on an image pinned by digest is
listed with that reason. A newer image that an earlier stage only compiles
with is not noticed.

### Databases

The data of a database belongs to one major version of it (the first number, as
in PostgreSQL 16 or 17). A newer major version started on that data either
refuses it or changes it for good. So patchbreech never moves a container to
another major version of PostgreSQL, MySQL, MariaDB, MongoDB, Redis, Valkey and
others like them, whatever its label says, and not by a moving tag such as
`latest` either. The newer version is listed, with the reason. For the first six
this also holds for an image built on top of theirs; the others are recognized by
the name of their image.

## Reaching engines

An engine's address is one of these:

| Address | What it is |
|---|---|
| `/var/run/docker.sock` or `unix:///var/run/docker.sock` | A socket on this machine. This is the default. |
| `npipe:////./pipe/docker_engine` | The named pipe of Docker on Windows. It has to be named; it is not looked for. |
| `tcp://host1.example.com:2376` | An engine reached over the network. |

An engine on the network gives whoever reaches it full control of its
machine. So patchbreech talks to one only over TLS, unless the address is
this machine itself (`localhost` or `127.0.0.1`) or you say
`--insecure-engine`:

```sh
./patchbreech --host tcp://host1.example.com:2376 --tls-verify --cert-path /etc/patchbreech/host1
```

One program can look after several engines. Give `--host` once for each,
with a name in front, and after a comma the folder of certificates when
that engine has its own:

```sh
./patchbreech \
  --host here=unix:///var/run/docker.sock \
  --host host1=tcp://host1.example.com:2376,certs=/etc/patchbreech/host1
```

The log names each engine before it is looked at, and each has its own
"Session done" line. An engine that cannot be reached counts as a failure
and does not stop the others.

The Compose files of an engine on another machine are on that machine. So
there, a container is not moved to a new version tag when that would mean
writing a Compose file, and an image built on the machine is not built
again. Both are listed with the reason.

Podman, Docker Swarm, Kubernetes and containerd each have their own section
below.

An agent (not only the standalone updater) reads `DOCKER_HOST`,
`DOCKER_TLS_VERIFY`, `DOCKER_CERT_PATH`, `DOCKER_API_VERSION`,
`PATCHBREECH_INSECURE_ENGINE`, `PATCHBREECH_CPU_COPY_MODE` and
`PATCHBREECH_DISABLE_MEMORY_SWAPPINESS` too.

## Podman

Podman's engine answers through the same kind of socket as Docker's. Turn it on
with `systemctl enable --now podman.socket` for root's containers, or with
`systemctl --user enable --now podman.socket` as a person for that person's own
(rootless) containers, and name it:

```sh
./patchbreech --run-once --host unix:///run/podman/podman.sock
```

`--podman-users` finds them all: root's socket and every
`/run/user/NUMBER/podman/podman.sock` there is when patchbreech starts. Run it as
root to reach other people's. Each engine is named after its person in the log,
such as `podman-alice`. The Compose files of another person's engine are left
alone, because what their containers' labels say must not make a program running
as root read or write files.

What is different from Docker:

- **Containers that systemd runs** (from a Quadlet file, or from a unit written by
  `podman generate systemd`) are not made again by patchbreech. It pulls the new
  image and restarts the unit, and systemd makes the container. If the restart
  fails or the new container does not stay up, the old image gets its name back
  and the unit is restarted once more. patchbreech runs `systemctl` for this, so
  it has to run on the machine itself, not in a container and not across the
  network; otherwise the update is only listed, with that reason. A new version
  tag is not written into unit files: change `Image=` there yourself.
- **A container in a pod** that no unit runs is listed but not updated, because
  making it again would take it out of its pod. So is a container that others
  were started to require (the "requires" option of `podman run`).
- The label `io.containers.autoupdate=local` makes patchbreech follow the image in
  local storage and ask no registry, as `podman auto-update` does. If you let
  `podman auto-update` run as well, leave its containers to one of the two, for
  example with the label `patchbreech.enable=false`.
- **A registry without encryption** has to be allowed in Podman's own settings as
  well, because Podman fetches the images. `--registry-plain` is only for what
  patchbreech asks. Docker makes an exception for a registry on the same machine;
  Podman does not. For root's containers, put this into
  `/etc/containers/registries.conf.d/plain.conf`; a person's own go into
  `~/.config/containers/registries.conf.d/plain.conf`:

  ```toml
  [[registry]]
  location = "registry.example.com:5000"
  insecure = true
  ```
- When a container is made again, the memory swappiness is left unset where the
  machine cannot hold one, and a processor limit given as "number of processors"
  is written as the equal time quota. `--cpu-copy-mode full` copies the limits
  unchanged and `none` leaves all of them out.

## Docker Swarm services

On a manager of a swarm, patchbreech also looks at every service. It compares
the digest (the fingerprint of an image) that the service is pinned to with the
one its tag has at the registry. When they differ, the swarm replaces the
service's containers as the service's own update settings say: how many at a time,
and whether to stop or go back when a new one fails. patchbreech waits up to
`--health-timeout` seconds and reports the result, including a rollback or a
paused update. Containers that belong to a service are never touched one by one.

The labels `patchbreech.enable`, `monitor-only`, `no-pull` and `min-age` work on a
service itself (for example `patchbreech.monitor-only=true`, added with `docker
service update`), and where you would type a container's name on the command line
you can type a service's.

On a worker nothing is done about services, and the log says so. A service whose
image the swarm did not pin to a digest is listed with that reason.

## Kubernetes

patchbreech looks at Deployments, StatefulSets, DaemonSets and CronJobs, and says
which of their images have something newer. From outside the cluster, give it a
kubeconfig file; inside, run it as a pod and use `--kubernetes`:

```sh
./patchbreech --run-once --kubeconfig /etc/patchbreech/kubeconfig --kube-namespace shop
```

It changes nothing unless both are true: it was started with `--kube-update`, and
the workload has the label or annotation `patchbreech.update=true`:

```sh
kubectl annotate deployment web patchbreech.update=true
```

It then pins the workload's image to the new digest (`nginx:1.27@sha256:...`),
waits up to `--health-timeout` seconds for the new pods to be ready, and sets the
old image back if they are not, or if they do not stay ready for the `--settle`
time, 10 seconds. A CronJob has nothing to wait for: its next job
takes the new image. A paused Deployment, or an update strategy of `OnDelete`, is
reported and left alone. If a tool such as Helm or a Git repository writes your
workloads, it will put its own image back at its next run; leave those workloads
without the annotation.

Which image an unpinned workload runs is read from its pods. A CronJob with no
pod left and no digest in its image is listed with that reason.

The kubeconfig file may use a token, a token file or a client certificate. A
file that signs in by running a program (`exec` or `auth-provider`, as cloud
providers write them) is refused: make a service account and give patchbreech its
token. The file is read by patchbreech's own reader for the usual layout; if it
says it cannot read yours, have `kubectl config view` write it out whole, as
JSON, and give patchbreech that file. Registry logins come from
patchbreech's own settings, not from the cluster's image pull secrets.

The smallest role it needs, here for one namespace (use a `ClusterRole` and a
`ClusterRoleBinding` for all of them). Without `--kube-update`, leave out `patch`.

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: patchbreech
  namespace: shop
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: patchbreech
  namespace: shop
rules:
- apiGroups: ["apps"]
  resources: ["deployments", "statefulsets", "daemonsets"]
  verbs: ["get", "list", "patch"]
- apiGroups: ["batch"]
  resources: ["cronjobs"]
  verbs: ["get", "list", "patch"]
- apiGroups: [""]
  resources: ["pods"]
  verbs: ["list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: patchbreech
  namespace: shop
subjects:
- kind: ServiceAccount
  name: patchbreech
  namespace: shop
roleRef:
  kind: Role
  name: patchbreech
  apiGroup: rbac.authorization.k8s.io
```

## containerd without Docker

`--host nerdctl://` looks at the containers of containerd through the `nerdctl`
command, in every namespace but Kubernetes' own (`k8s.io`);
`--host nerdctl://NAME` looks at one namespace. patchbreech only says which
containers have a newer image. It does not update them: containerd's own
interface needs software that patchbreech does not carry, and `nerdctl` does not
tell enough about a container to make it again exactly as it was. Containers made
only with the `ctr` command are not looked at.

## Reaching registries

**Logins** are taken, in this order, from:

1. `--registry-user-file` and `--registry-password-file`, for the one
   registry `--registry-host` names. A password is only ever read from a
   file.
2. A credential helper named in Docker's `config.json`: `credHelpers` for one
   registry, or `credsStore` for all. The helper is a program called
   `docker-credential-<name>` that has to be on the `PATH`.
3. The `auths` part of `config.json`, which `docker login` writes.

`config.json` is looked for in `~/.docker`, or in the folder `DOCKER_CONFIG`
names.

**A proxy** is used when `HTTPS_PROXY` or `HTTP_PROXY` is set, except for
the hosts in `NO_PROXY`. That covers the questions patchbreech asks; the
engine pulls images through its own proxy setting.

**Mirrors** of Docker Hub that the engine is set up with (`registry-mirrors`
in its `daemon.json`) are asked first, then Docker Hub. A mirror is given its
own stored login, never Docker Hub's.

**Certificates of your own** go where Docker keeps them:
`/etc/docker/certs.d/registry.example.com:5000/ca.crt` for an authority, and
`client.cert` with `client.key` for a client certificate. A registry whose
certificate should not be checked, or that uses no encryption, has to be
named in `--registry-unverified` or `--registry-plain`. There is no switch
that turns checking off for every registry.

patchbreech asks a registry for a tag's digest with a HEAD request, which
does not count against Docker Hub's limit on downloads. When that is not
answered it asks again with GET, which does count. It does not ask again
after "too many requests" or "not found".

## Holding updates back

**By age.** With `--min-age 3d`, or the label `patchbreech.min-age=3d`, a new
image is taken only three days after it was made. Until then the container is
listed with the day it will be taken. The age comes from the creation time
written in the image, so it helps against a release that is withdrawn after a
day, not against somebody who writes a false date. An image that gives no
creation time is not taken. The label of Watchtower's maintained fork,
`com.centurylinklabs.watchtower.cooldown-delay`, means the same. An image
built on the machine is not held back.

A portal's policy has a setting of its own, the days to wait, which counts
from when the update was first seen. The two add up: the label holds an
update back by the age of the image, and the policy then by how long it has
been listed.

**By disk space.** With `--disk-max 40GB`, a run that finds the engine's
images already taking 40 GB or more pulls nothing, changes nothing and says
so. `--disk-warn 80%` only warns, at 32 GB here. What is measured is what
`docker system df` calls images, not the free space on the disk, and it is
measured once at the start of a run. If the engine does not say, nothing is
pulled.

## Building images again from Git

If you build an image yourself from a Git repository, no registry has a newer
one. patchbreech can watch the repository instead: when the branch or tag moves
to a new commit, it builds the image again and replaces the container.

Say where the image comes from with a label on the container:

```yaml
services:
  app:
    image: my-app
    labels:
      patchbreech.git-repo: https://github.com/example/app.git
      patchbreech.git-ref: main
```

The container engine downloads the repository and builds it, so Git doesn't have to
be installed. The first time, patchbreech can't tell which commit your image was built
from unless the image says so (the label `org.opencontainers.image.revision`), so it
builds it once. If the new container doesn't work, the old one and the old image come
back, as with any other update.

| Label | Meaning |
|---|---|
| `patchbreech.git-repo` | The repository. It has to be an `https://` address. |
| `patchbreech.git-ref` | The branch or tag to follow. Without it, the repository's default branch. |
| `patchbreech.git-context` | The folder in the repository to build, if it isn't the top one. |
| `patchbreech.git-dockerfile` | The Dockerfile's name, if it isn't `Dockerfile`. |
| `patchbreech.git-watch` | `false` turns this off for the container. `true` turns it on for a Compose service whose `build` is a Git address. |

| Flag | Variable (after `PATCHBREECH_`) | Meaning |
|---|---|---|
| `--git` | `GIT` | Watch every container that has a repository, including Compose services built from a Git address and containers with Watchtower's `git-repo` label. |
| `--git-image` | `GIT_IMAGE` | Name the repository here instead of in a label: `my-app=https://github.com/example/app.git#main`. |
| `--git-token-file` | `GIT_TOKEN_FILE` | A file with a token, for private repositories. |
| `--git-host` | `GIT_HOST` | The server the token is for. No other server is ever sent the token. Normally `github.com`. |
| `--git-user` | `GIT_USER` | The user name that goes with the token, if your server cares about it. |

## Asking it over the web

Another program, such as a deploy script, Home Assistant or a dashboard, can
start a run or ask what is waiting. patchbreech answers plain HTTP requests when
you give it an address to listen on and a file with a *token*, a password of 16
characters or more that you make up:

```sh
./patchbreech --schedule "0 0 5 * * *" --api-listen 127.0.0.1:8080 --api-token-file /run/secrets/api-token
```

Send the token with each request:

```sh
curl -X POST -H "Authorization: Bearer $(cat /run/secrets/api-token)" http://127.0.0.1:8080/v1/update
```

| Request | What it does |
|---|---|
| `POST /v1/update` | Updates containers now. |
| `POST /v1/check` | Looks for updates and changes nothing. |
| `GET /v1/containers`, `GET /v1/images` | Lists the containers or images, and which have an update waiting. |
| `GET /v1/status` | How the last run went. |
| `GET /v1/history` | The last 500 runs, newest first. `?limit=`, `?since=` and `?until=` narrow it down. |
| `GET /v1/metrics` | The numbers of the last run, for Prometheus. |
| `GET /v1/events` | A stream of what happens, while you stay connected. At most 20 can listen. |
| `GET /v1/config` | The settings patchbreech was started with, without secrets. |
| `GET /v1/health` | Whether it is running well. Needs no token. |

The two `POST` requests take these additions to the address:

- `?container=NAME` or `?image=NAME` for only some containers.
- `async=true` to get an answer at once instead of when the run is done.
- `timeout=` for the longest the run may take, such as `90s` or `10m`. The most,
  and what you get without it, is 30 minutes.

Only one run happens at a time. If one is already under way, a request for
everything is answered with status 429, and a request for some containers waits
its turn. After 10 requests with a wrong token within a minute, further requests
are refused until the minute is over.

| Flag | Variable (after `PATCHBREECH_`) | Meaning |
|---|---|---|
| `--api-listen` | `API_LISTEN` | The address and port to answer on, such as `127.0.0.1:8080`. |
| `--api-token-file` | `API_TOKEN_FILE` | The file with the token. |
| `--api-tls-cert`, `--api-tls-key` | `API_TLS_CERT`, `API_TLS_KEY` | A certificate and its key, to answer over HTTPS. Use them when other machines connect, because without them the token can be read on the way. |
| `--no-schedule` | `NO_SCHEDULE` | Never run by itself, only when a request asks for it. |
| `--run-at-start` | `RUN_AT_START` | Run once as soon as patchbreech starts, and then on the schedule. |

## Coming from Watchtower

Everything has the same name where that was possible. Settings begin with
`PATCHBREECH_` instead of `WATCHTOWER_`, and your labels can stay as they are.

| Watchtower | patchbreech |
|---|---|
| `--cleanup`, `--monitor-only`, `--no-pull`, `--no-restart`, `--revive-stopped`, `--remove-volumes`, `--include-stopped`, `--include-restarting`, `--stop-timeout` | the same |
| `--label-enable`, `--label-take-precedence`, `--scope`, `--disable-containers`, `--enable-containers-by-label`, `--disable-containers-by-label`, `--monitor-image-names`, `--skip-image-names`, container names | the same |
| `--schedule`, `--interval`, `--run-once` | the same |
| `--rolling-restart` | Not needed: containers are always updated one at a time. |
| `--enable-lifecycle-hooks` | Not needed: the commands in a container's labels always run. |
| Commands: `lifecycle.pre-check`, `pre-update`, `post-update`, `post-check`, their `-timeout`, `lifecycle.uid` and `gid` | the same labels |
| Labels `enable`, `monitor-only`, `no-pull`, `scope`, `depends-on`, `stop-signal`, `copy-file` | the same labels |
| `--host`, `DOCKER_HOST` | the same |
| `--api-version`, `DOCKER_API_VERSION` | the same |
| `--tlsverify`, `DOCKER_TLS_VERIFY` | `--tls-verify`, `DOCKER_TLS_VERIFY` |
| `--cert-path`, `DOCKER_CERT_PATH` | the same |
| `--disable-memory-swappiness` | the same, `PATCHBREECH_DISABLE_MEMORY_SWAPPINESS` |
| `--cpu-copy-mode` | the same, `PATCHBREECH_CPU_COPY_MODE` |
| `REPO_USER`, `REPO_PASS` | `--registry-user-file`, `--registry-password-file`, and `--registry-host` for a registry other than Docker Hub. The variables themselves are not read. |
| `DOCKER_CONFIG` | the same |
| `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY` | the same |
| `--registry-tls-skip` | `--registry-unverified`, naming each registry |
| `--registry-tls-min-version` | `--registry-tls-min` |
| `--warn-on-head-failure` | the same, `PATCHBREECH_WARN_ON_HEAD_FAILURE` |
| `--cooldown-delay`, label `...watchtower.cooldown-delay` | `--min-age`, label `patchbreech.min-age`; Watchtower's label is read too |
| `WATCHTOWER_COOLDOWN_PLATFORM_OS`, `_ARCH`, `_VARIANT` | not needed: the engine is asked what it runs on |
| `--disk-space-max` | `--disk-max` |
| `--disk-space-warn` | `--disk-warn` |
| `--git-enable`, `--git-image` | `--git`, `--git-image` |
| `--git-auth-token`, `--git-password`, `--git-username` | `--git-token-file`, `--git-user`, and `--git-host` for a server other than GitHub |
| `--git-dockerfile`, `--git-context`, and the labels `git-repo`, `git-ref`, `git-watch`, `git-context`, `git-dockerfile` | the same labels |
| `--update-on-start` | `--run-at-start` |
| `--http-api-update`, `--http-api-containers`, `--http-api-metrics` and the others that switch one address on | `--api-listen`: all addresses are there |
| `--http-api-host`, `--http-api-port` | `--api-listen host:port` |
| `--http-api-token` | `--api-token-file`, a file with the token |
| `--http-api-tls-cert`, `--http-api-tls-key` | `--api-tls-cert`, `--api-tls-key` |
| `--http-api-periodic-polls` | Not needed: the schedule goes on. `--no-schedule` turns it off. |

Some things work differently:

- If a new container doesn't start or isn't healthy, patchbreech puts the old one
  back. Watchtower leaves you with the broken one.
- If a `pre-update` command fails, patchbreech doesn't update that container.

## Output

One line per event, and one summary line per run:

```
time="2026-10-06T23:53:27-04:00" level=info msg="Session done" Failed=0 Scanned=1 Updated=1 Available=0 Skipped=0
```

`Available` counts monitor-only containers with an update waiting.
`Skipped` counts containers that cannot be updated, each with its reason on
a line of its own.
