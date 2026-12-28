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
- Updates Compose services after the services they depend on, and restarts
  a dependent whose `depends_on` entry says `restart: true`.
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
| `--scope` | `SCOPE` | Only touch containers labeled with this scope. |
| `--include-stopped` | `INCLUDE_STOPPED` | Also update created and exited containers. |
| `--include-restarting` | `INCLUDE_RESTARTING` | Also update restarting containers. |
| `--stop-timeout` | `TIMEOUT` | Seconds to wait for a container to stop. Default 10. |
| `--preflight` | | Build, compare and discard the replacement of every selected container without starting it. Prints the names of any settings that would differ, never their values. Exit status 1 if any differ. |
| `--health-check` | | Exit 0 if a running patchbreech's scheduler is alive, 1 if not. |
| `--settle` | `SETTLE` | Seconds a new container without a health check must stay up before the old one is discarded. Default 10. |
| `--health-timeout` | `HEALTH_TIMEOUT` | Longest wait, in seconds, for a new container's health check. Default 300. |
| `--host` | `DOCKER_HOST` | Path of the Docker engine socket. This one variable is read as it is, without the prefix. |

Names given after the flags limit the run to those containers.

## Labels

Each label is named `patchbreech.<name>`.

The labels of Watchtower are read too, so a container keeps its treatment
without a change to its compose file: `com.centurylinklabs.watchtower.enable`,
`.monitor-only` and `.scope` mean what `patchbreech.enable`, `.monitor-only`
and `.scope` do, and where a container has both, patchbreech's own wins. A
container with Watchtower's `no-pull=true` or a command to run around an
update (`lifecycle.*`), which patchbreech does not do, is reported and not
updated until `patchbreech.enable=true` is on it.

| Label | Meaning |
|---|---|
| `enable=false` | Never touch this container. |
| `enable=true` | Touch this container when `--label-enable` is set. |
| `monitor-only=true` | Report an available update for this container but do not apply it. |
| `scope=<name>` | This container belongs to the instance started with `--scope <name>`, and to no other. |
| `follow=<line>` | Move this container from one version tag to the next, no further than the line: `1.30` for 1.30.1 to 1.30.2, `1` for 1.30.1 to 1.31.0, `any` for no limit. |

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

## Output

One line per event, and one summary line per run:

```
time="2026-10-06T23:53:27-04:00" level=info msg="Session done" Failed=0 Scanned=1 Updated=1 Available=0 Skipped=0
```

`Available` counts monitor-only containers with an update waiting.
`Skipped` counts containers that cannot be updated, each with its reason on
a line of its own.
