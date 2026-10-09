# Backing up a portal, and moving one

The portal keeps everything in one PostgreSQL database. Two commands of the
program itself carry a whole portal out of a database and into another, so
that nobody needs another tool to keep a copy or to move to a new server:

```
patchbreech portal backup <file>
patchbreech portal restore <file>
```

Both find the database the way the portal does: `--database-file` naming
a file that holds the address, or the variable `PATCHBREECH_DATABASE_FILE`.
(The address itself in `PATCHBREECH_DATABASE` still works and draws a
warning: it holds a password. Typed after `--database` it is refused.) Flags come before the
file's name.

## Backup

A backup may be made while the portal runs. It is read in one transaction,
so the file holds the portal as it was at one moment, whatever happens
meanwhile. It never writes over a file: name one that is not there yet.

The file holds everything the database does. That includes what nobody else
should read: the hashes of passwords and of the administrator token, the
keys of second factors, the hashes of API keys and of device secrets, and
the text of every saved script. It is written readable by its owner alone;
keep it that way wherever it goes.

What is not in it: the portal's log files, which are files in its data
directory and are copied like any others.

## Restore

A restore fills a database that holds no portal yet: a new, empty one. It
does so in one transaction and counts every table before it commits, so
either the whole portal is there afterwards or the database is as it was.
It refuses a database that already holds a portal, a file that was cut
short or is damaged, and a file from a newer version than the program.

Then start the portal on that database. Devices keep their identities, so
their agents carry on as if nothing had happened once the portal answers at
the address they know. Browsers that were signed in still are. The
administrator token is the one the old portal had.

## Moving to another server

1. `patchbreech portal backup portal.backup`, with the old database's address.
2. Stop the portal.
3. Make an empty database on the new server.
4. `patchbreech portal restore portal.backup`, with the new address.
5. Start the portal with the new address.

Anything a device reported between steps 1 and 2 is not in the file; it
reports again at its next interval. To lose nothing at all, stop the portal
first and back up afterwards: the backup does not need the portal.

## A lost administrator token

```
patchbreech portal new-admin-token <file>
```

It finds the database as the other two commands do, gives the portal in it
a new administrator token, and writes that token to the file, which must
not exist yet and is made readable by its owner alone. The old token stops
working and every session opened with it ends; accounts, their passwords
and their sessions are untouched. The activity record gets a line saying so.

The portal must be stopped first, and the command refuses while one is
running: a running portal would not hear of the change. Whoever can run it
holds the database's password and so already holds everything the portal
keeps; it gives nobody anything they could not take.

## The file

Plain text in UTF-8, one JSON value to a line.

The first line says what the file is:

```
{"patchbreech_backup":1,"program":"0.34.0","schema":1,"made":"2026-10-07T21:59:59Z"}
```

`patchbreech_backup` is the number of this format, `program` the version
that wrote the file, `schema` the step its database's schema was at.

Every line after it is an object with one member, whose name says what the
line holds:

| Name | Holds | How many |
|------|-------|----------|
| `portal` | the hash of the administrator token, unused tokens for adding devices, which default tags were given, the settings that were changed | one |
| `tag` | a tag, with its rule if it has one | one for each tag |
| `role` | a role an administrator made: its level in each area | one for each; the built-in roles are not in the file |
| `script` | a saved script | one for each |
| `job` | a job or a policy | one for each |
| `account` | an account, with its API keys | one for each |
| `picture` | `account`, and `png`: that account's picture as base64 | one for each account that has one |
| `session` | `id`, the hash of a signed-in browser's cookie, and the session | one for each |
| `device` | a device with its latest report: what is pending, the asset, the results of the security-setting checks, what is inside its containers | one for each; a device that looks after others comes before them |
| `software` | `device`, and `packages`: every piece of software that device last reported | one for each device that reported any |
| `run` | one job on one device, once, with its steps and what the device said happened | one for each |
| `report_result` | a spreadsheet a scheduled report made, with whose report it was and when | one for each that is kept |
| `number` | a number of one day, which the Dashboards page is drawn from: `day`, `scope` (empty for the whole fleet, `tag:` and a tag's name for one tag), `name` and `value` | one for each |
| `event` | a line of the activity record | one for each, oldest first |

The last line closes the file and says how many lines came between the
first and it:

```
{"end":{"lines":1234}}
```

A file without that line was cut short, and is not restored.

The members of each value are those the program's own types have, named as
in its source (`cmd/patchbreech/portal*.go`): a device's are `id`,
`secret_hash`, `name`, `enrolled`, `last_seen`, `report` and so on. A moment
is written as in RFC 3339. A member that holds nothing is left out.
