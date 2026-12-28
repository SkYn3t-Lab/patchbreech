# Backing up a portal, and moving one

The portal, the website that shows your machines, keeps everything in one
PostgreSQL database. Two commands save it all to a file and put it back, on the
same server or a new one:

```
patchbreech portal backup <file>
patchbreech portal restore <file>
```

Tell them where the database is the same way you tell the portal: with
`--database-file`, naming a file that holds the database's address, or with the
variable `PATCHBREECH_DATABASE_FILE`. Options go before the file name. The
variable `PATCHBREECH_DATABASE`, which holds the address itself, also works but
prints a warning, because the address contains a password. Typing the address
after `--database` is refused.

## Backup

You can back up while the portal is running. The file holds the portal exactly as
it was at one moment. The command never overwrites a file, so give a name that
does not exist yet.

**Protect the file.** It holds everything in the database, including things nobody
else should see: fingerprints (hashes) of passwords, of the administrator token
(the password-like code the portal was first set up with), of API keys and of
device secrets; the keys of second sign-in steps; and the text of every saved
script. Only you can read the new file. Keep it that way wherever you copy it.

The portal's log files are not in the backup. They are in the portal's data
folder; copy them like any other files.

## Restore

To restore, create a new, empty database and run `patchbreech portal restore` on
it. The restore either brings back the whole portal or leaves the database as it
was. It refuses a database that already has a portal, a file that is cut short or
damaged, and a file made by a newer version of patchbreech.

Then start the portal on that database. Your devices reconnect by themselves once
the portal answers at the same address as before. Signed-in browsers stay signed
in, and the administrator token is the old one.

## Moving to another server

1. Run `patchbreech portal backup portal.backup` with the old database's address.
2. Stop the portal.
3. Create an empty database on the new server.
4. Run `patchbreech portal restore portal.backup` with the new address.
5. Start the portal with the new address.

What devices report between steps 1 and 2 is not in the file; they report it again
later. To lose nothing, stop the portal before you back up. The backup works with
the portal stopped.

## A lost administrator token

If you have lost the administrator token, stop the portal and run:

```
patchbreech portal new-admin-token <file>
```

It finds the database the same way as the other two commands, and writes a new
token to the file, which must not exist yet and is readable only by you. Start the
portal again and sign in with the new token.

The old token stops working, and everybody who signed in with it is signed out.
Accounts and their passwords stay, and people signed in with them stay signed in.
The activity record notes the change.

The command refuses while the portal is running. It needs the database password,
and whoever has that password can already read everything the portal stores.

## The file

You only need this section if you want to read a backup file yourself. It is
plain UTF-8 text with one JSON value per line.

The first line describes the file:

```
{"patchbreech_backup":1,"program":"0.34.0","schema":1,"made":"2026-10-07T21:59:59Z"}
```

`patchbreech_backup` is the number of this file format, `program` the version that
wrote the file, and `schema` the version of the database's layout.

Each following line is an object with one member, whose name says what the line
holds:

| Name | What it holds | How many lines |
|------|-------|----------|
| `portal` | the administrator token's hash, unused tokens for adding devices, which default tags were given, changed settings | one |
| `tag` | a tag, with its rule if it has one | one per tag |
| `role` | a role an administrator made, with its level in each area | one per role; built-in roles are not saved |
| `script` | a saved script | one per script |
| `job` | a job or a policy (a job that repeats by itself) | one each |
| `account` | an account, with its API keys | one per account |
| `picture` | `account`, and `png`: the account's picture as base64 | one per account with a picture |
| `session` | `id`, the hash of a signed-in browser's cookie, and the session | one per session |
| `device` | a device with its latest report: pending updates, hardware and system, and what is inside its containers | one per device; devices that look after others come first |
| `software` | `device`, and `packages`: all software that device last reported | one per device that reported any |
| `fixes` | `device`, and `fixes`: how long that device waited for each of its security fixes | one per device that has any |
| `run` | one job on one device, once, with its steps and what the device reported | one each |
| `report_result` | a spreadsheet made by a scheduled report, whose report it was and when | one per spreadsheet kept |
| `number` | one daily number for the Dashboard's charts: `day`, `scope` (empty for all devices, `tag:` plus a name for one tag), `name` and `value` | one each |
| `event` | a line of the activity record | one each, oldest first |

The last line counts the lines between the first line and itself:

```
{"end":{"lines":1234}}
```

A file without this line was cut short and cannot be restored.

The members of each value are named as in the source code (`internal/portal/`).
For example, a device has `id`, `secret_hash`, `name`, `enrolled`, `last_seen`
and `report`. Times are written in RFC 3339 form. Empty members are left out.
