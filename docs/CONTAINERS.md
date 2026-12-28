# Updating containers

patchbreech updates running containers when there is a newer image. The portal and
patchbreech Personal do this too. This manual explains how it works, and how to use
patchbreech for containers alone, on one machine and without a portal.

## What the container updater does

- Asks the registry for the digest a tag points at and pulls only when it
  has changed.
- Recreates the container from the new image with the same settings:
  environment, mounts, networks and fixed addresses, limits, restart policy,
  labels. Anonymous volumes are carried over with their data.
- Keeps the old container, renamed, until the new one has proved itself:
  healthy by its own health check, or still up after a settle time when it
  has none. If the new one cannot be created or started, fails its health
  check, exits or restart-loops, the old one is put back and started again.
- Updates containers in the right order. A container that needs another one is
  updated after it, and restarted with it where that is needed. See "Containers
  that need each other".
- Says so plainly when it cannot update something: an image pinned by
  digest, an image built by hand, a container started from an image ID.
- Builds an image again that Compose built on the machine, when the image it
  is built on has moved. See "Images built on the machine".
- Has no third-party dependencies. It speaks to the Docker engine and to
  registries with the Go standard library alone, and negotiates the engine
  API version itself.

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

It needs access to the Docker socket (`/var/run/docker.sock`, or
`DOCKER_HOST=unix:///path`).

As a container:

```sh
docker run -d --name patchbreech \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -e TZ=America/New_York \
  ghcr.io/skyn3t-lab/patchbreech --schedule "0 0 5 * * *" --cleanup
```

`ghcr.io/skyn3t-lab/patchbreech` is built by GitHub from the tag of each
release, for amd64 and arm64: under its version, such as `:26.12.10`, and the
newest as `:latest`. `docker build -t patchbreech .` makes the same image from
the source.

The image holds the binary, a certificate bundle and the program built
for each system in `/programs`, which a portal hands out, and nothing else. Its
health check runs `patchbreech --health-check`, which fails when the
scheduler has stopped showing signs of life or a run that was due has not
started, so a process that is up but no longer scheduling is reported as
unhealthy.

## Settings

Every flag can also be given as an environment variable named
`PATCHBREECH_<NAME>`.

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
| `--host` | `DOCKER_HOST` | Path of the Docker engine socket. This one variable is read as it is, without the prefix. |

Names given after the flags limit the run to those containers.

Container and image names can be patterns (regular expressions). A pattern has to
match the whole name: `web-.*` matches `web-1` and `web-shop`, and `web` matches only
`web`.

## Telling somebody

The container updater can send you a message after it has run, saying which
containers it updated, which have an update waiting and which failed. It can
send to chat services, to your phone, by mail, to a web address or to a
program of your own.

Each place to send to is written as one line called an address, in the same
form Watchtower uses, so an address you already have for Watchtower works here.
For example, `ntfy://ntfy.sh/my-updates` sends to the topic `my-updates` on the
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

To word the message yourself, write a template in Go's `text/template`
language and name its file with `--notify-template`. For example, this one
lists what was updated:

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

### Coming from Watchtower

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

You put these labels on the containers you want to treat differently. Write each
one as `patchbreech.<name>`.

If you used Watchtower before, you can keep its labels: patchbreech understands
`com.centurylinklabs.watchtower.<name>` too. If a container has both, the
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

A container with a health check is kept only if it becomes healthy. For one
without a health check, you can name a check yourself:

| Label | The new container is kept once |
|---|---|
| `patchbreech.ready=http://:8080/health` | that address answers without an error |
| `patchbreech.ready=tcp://:5432` | something accepts connections on that port |
| `patchbreech.ready=redis-cli ping` | the command succeeds inside the container |

If that doesn't happen within `--health-timeout`, the old container is put back.
The first two need patchbreech to be able to reach the container over the network.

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

The data of a database belongs to one major version of it, and a newer one
started on it either refuses or changes it for good. So a container is
never taken across a major version of PostgreSQL, MySQL, MariaDB, MongoDB,
Redis, Valkey and others like them, whatever its label says, and not by a
moving tag such as `latest` either. The newer version is listed, with
the reason. For the first six this holds for an image built on theirs too;
others are known by the name of their image.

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
