# For an AI assistant: `patchbreech mcp`

`patchbreech mcp` connects an AI assistant to your portal. The assistant can then
answer questions about your devices and, if you allow it, install updates. It works
with any assistant that supports the
[Model Context Protocol](https://modelcontextprotocol.io) (MCP).

(On one computer without a portal it is `patchbreech home mcp`:
[HOME.md](HOME.md), "As tools for an AI assistant".)

It is a client of [the API](API.md) and of nothing else. It reads no
database and holds no permission of its own: what its key may not do, the
portal refuses, and the assistant is told why in the portal's words.

There are two ways to it: the program below, started by the assistant's own
program on the machine it runs on, and [the portal's own
address](#at-the-portals-own-address) for an assistant that runs somewhere
else.

## Starting it

```sh
patchbreech mcp --portal https://portal.example --api-key-file /etc/patchbreech/assistant.key
```

| Option | Environment | What |
|---|---|---|
| `--portal` | `PATCHBREECH_PORTAL` | The portal's address. `https`, or `http` to this same machine only. |
| `--api-key-file` | `PATCHBREECH_API_KEY_FILE` | A file that holds the API key and nothing else. |
| | `PATCHBREECH_API_KEY` | The key itself, in place of a file. It is used and warned about: a file is better. |
| `--ca` | `PATCHBREECH_CA` | A certificate authority to trust for the portal, besides the system's. |

A key is never an option of the command, where other users of the machine
could read it. A redirect is not followed, so the key is sent to the
address given and nowhere else.

## A key with the least permissions

Make the assistant a key of its own, under **API keys** on your account
page. Every permission starts at no access.

1. For looking only, give `read` on what it should see, such as `devices`,
   `vulnerabilities` and `overview`. Without any `write`, and without
   `install` and `restart`, it can change nothing.
2. Add `jobs` at `read` if it should see jobs and their results.
3. Add `write` permissions only for what it should do: `devices` to have a
   device check for updates, `install`, `restart`, and `jobs` to make and
   run jobs.
4. Hold the key to tagged or chosen devices if it has no business with the
   rest, and give it a last day.

Save the key in a file that only you can read, then name the file.

An assistant reads names, versions, job output and the activity record,
which machines and people wrote. Such text can try to steer it. The key is
what limits the harm: give `write` only if you will look at what the
assistant asks to run before it runs.

## Configuring an assistant

The file and its place are the assistant's own; many take this shape:

```json
{
  "mcpServers": {
    "patchbreech": {
      "command": "/usr/local/bin/patchbreech",
      "args": ["mcp", "--portal", "https://portal.example", "--api-key-file", "/etc/patchbreech/assistant.key"]
    }
  }
}
```

## At the portal's own address

A portal answers the same protocol at `https://portal.example/mcp`, so an
assistant that cannot start a program, because it runs on another machine or
in somebody's cloud, needs the address and a key and nothing else:

```json
{
  "mcpServers": {
    "patchbreech": {
      "type": "http",
      "url": "https://portal.example/mcp",
      "headers": { "Authorization": "Bearer pb_..." }
    }
  }
}
```

The key goes with every request in that header, never in the address. Each
tool asks the API with it, so its permissions, its devices, its last day and
its share of requests a minute hold here as they do there, and each request a
tool makes is in the portal's log under the key's name. A request that names
the page of another site as its origin is refused.

Two kinds of tool are left out here: the one that makes a token for adding
devices and those that take a password. Both use a file on the machine the
tools run on, which would be the portal's. There is no sign-in by OAuth: an
assistant that offers nothing else cannot be connected this way.

An assistant in somebody's cloud reads what its tools answer there. Give such
a key only what you would send to them.

## The tools

A list answers `total`, the size of the whole list, `result`, and
`next_after` when more follow: ask again with `after` set to it. It is
asked for 50 items unless `limit` says otherwise. An answer over 4 MB is
refused with the advice to ask for fewer. [The API](API.md) says what each
answer holds.

| Tool | Changes | What | Needs |
|---|---|---|---|
| `key_info` | no | What the key is and may do. | every key |
| `overview` | no | The Dashboard's counts. | `overview`: read |
| `daily_numbers` | no | The numbers behind its charts. | `overview`: read |
| `list_devices` | no | Every device. | `devices`: read |
| `get_device` | no | One device with its pending updates. | `devices`: read |
| `list_patches` | no | Pending updates across devices. | `devices`: read |
| `patching_times` | no | How long security fixes took and what is past its deadline. | `overview`: read |
| `list_not_covered` | no | Updates nothing installs. | `devices`: read |
| `device_software` | no | A device's installed software. | `inventory`: read |
| `search_software` | no | Where a package is installed. | `inventory`: read |
| `list_containers` | no | Running containers. | `inventory`: read |
| `device_containers` | no | A device's containers and what is inside. | `inventory`: read |
| `list_vulnerabilities` | no | Vulnerabilities that pending updates fix. | `vulnerabilities`: read |
| `list_jobs` | no | Jobs. | `jobs`: read |
| `list_policies` | no | Policies. | `jobs`: read |
| `get_job` | no | A job or policy with each run's results. | `jobs`: read |
| `list_tags` | no | Tags. | `tags`: read |
| `list_activity` | no | Who did what. | `activity`: read |
| `list_scripts` | no | The saved scripts, without their text. | `scripts`: read |
| `get_script` | no | One saved script with its text. | `scripts`: read |
| `list_held` | no | The names that nothing installs. | `devices`: read |
| `list_software_rules` | no | The rules about software. | `inventory`: read |
| `list_package_checks` | no | The checks tied to a package. | `scripts`: read |
| `list_vendor_releases` | no | Where programs come from that no package manager knows. | `scripts`: read |
| `export_setup` | no | The portal's setup as one document: settings, roles, tags, scripts, holds, rules, checks, programs, and jobs on a schedule. | `settings`: read, and what each section's page needs |
| `list_settings` | no | Every setting of the portal, with its value, its default and what it can be. | `settings`: read |
| `read_log` | no | A day of the portal's log or of one device's. | `logs`: read |
| `list_reports` | no | The reports made on a schedule and what each made. | `reports`: read |
| `list_accounts` | no | The accounts, never a password or a key. | `accounts`: read |
| `list_roles` | no | Every role with what it holds. | `accounts`: read |
| `list_sign_in_providers` | no | The identity providers people sign in through. | `settings`: read |
| `list_enrollment_tokens` | no | The tokens in force that let machines join, never a token itself. | `enrollment`: write |
| `check_device` | yes | A device refreshes its lists and reports. | `devices`: write |
| `install_updates` | yes | Installs on one device. | `install`: write; `restart`: write to restart |
| `restart_device` | yes | Restarts a device. | `restart`: write |
| `create_job` | yes | Makes a job or a policy. | `jobs`: write, and what the job does |
| `job_action` | yes | Runs, approves, skips, enables or disables one. | `jobs`: write, and what the job does |
| `cancel_run` | yes | Calls off a run no device has started. | `jobs`: write |
| `create_tag` | yes | Makes a tag, by hand or by a rule. | `tags`: write |
| `plan_tag` | yes | Says how important a tag's devices are and sets their deadlines. | `tags`: write |
| `delete_tag` | yes | Deletes a tag from every device. | `tags`: write |
| `set_device_tags` | yes | Replaces the tags put on one device by hand. | `tags`: write |
| `tag_devices` | yes | Puts a tag on many devices, or takes it off. | `tags`: write |
| `end_device` | yes | Ends a device's access for good. | `enrollment`: write |
| `create_enrollment_token` | yes | Makes a token for adding devices and writes it to the file named. The token is not in the answer. | `enrollment`: write |
| `withdraw_enrollment_token` | yes | Ends a token at once. | `enrollment`: write |
| `create_script` | yes | Saves a new script, which jobs can run on devices. | `script-editing`: write |
| `update_script` | yes | Replaces a script's name, shell and text. | `script-editing`: write |
| `delete_script` | yes | Deletes a saved script. | `script-editing`: write |
| `hold_updates` | yes | Keeps updates of a name from being installed. | `settings`: write |
| `change_hold` | yes | Says anew why something is held and when to look at it again. | `settings`: write |
| `release_hold` | yes | Lets go of a hold. | `settings`: write |
| `create_software_rule` | yes | Makes a rule about software. | `settings`: write |
| `delete_software_rule` | yes | Deletes a rule about software. | `settings`: write |
| `create_package_check` | yes | Makes a check tied to a package. | `scripts`: write |
| `delete_package_check` | yes | Deletes a check tied to a package. | `scripts`: write |
| `run_package_check` | yes | Sends a check to its devices again. | `scripts`: write |
| `create_vendor_release` | yes | Says where a program comes from. | `scripts`: write |
| `update_vendor_release` | yes | Replaces where a program comes from. | `scripts`: write |
| `delete_vendor_release` | yes | Deletes where a program comes from. | `scripts`: write |
| `apply_setup` | yes | Makes the portal hold what such a document says; says what it would do with `dry_run`. | `settings`: write, and what each section's page needs |
| `change_setting` | yes | Sets one setting of the portal, for everybody who uses it. | `settings`: write |
| `reset_settings` | yes | Puts every setting back to its default. | `settings`: write |
| `send_test_mail` | yes | Sends a test message to the address of the key's account. | `settings`: write |
| `create_report` | yes | Sets up a report for the key's account. | `reports`: write |
| `report_action` | yes | Makes a report now, or turns it off or on. | `reports`: write |
| `delete_report` | yes | Removes a report with everything it made. | `reports`: write |
| `create_account` | yes | Makes an account, its password read from a file on the machine the tools run on. | `accounts`: write |
| `change_account` | yes | Changes an account's role or address, turns it off or on, signs it out everywhere, or takes its second factor or its sign-in connections away. | `accounts`: write |
| `sign_out_everybody` | yes | Signs every browser out, so that everybody has to sign in again. | `accounts`: write |
| `set_account_password` | yes | Sets an account's password from a file on the machine the tools run on. | `accounts`: write |
| `delete_account` | yes | Deletes an account. | `accounts`: write |
| `create_role` | yes | Makes a role. | `accounts`: write |
| `update_role` | yes | Replaces what a role holds. | `accounts`: write |
| `delete_role` | yes | Deletes a role, its accounts given another. | `accounts`: write |
| `create_sign_in_provider` | yes | Adds a sign-in provider. | `settings`: write |
| `update_sign_in_provider` | yes | Replaces a sign-in provider's settings. | `settings`: write |
| `delete_sign_in_provider` | yes | Removes a sign-in provider. | `settings`: write |

A token for adding devices is a secret, and what an assistant reads stays in
its conversation. So `create_enrollment_token` has to be told a `file` on the
machine these tools run on: the token is written there, for its owner alone,
and the answer holds its ID, its label, how many machines it may add, when it
ends and where it was written, and never the token. A file that is there
already is not written over, and then nothing is asked of the portal. A key
that is for some devices only changes no tag and makes and reads no token
([API.md](API.md), "Changing the fleet").

A tool that changes something says so at the start of its description and
is marked as not read-only, which an assistant may use to ask you first. At
most 120 calls are taken in a minute, four at a time.

If a change gets no whole answer, the tool says that it is not known
whether it was done. Canceling a call stops the waiting for it, not what
the portal has already taken.

## The protocol

Both revisions in use are answered: a client that names `2026-07-28` with
each request, and one that begins with `initialize`, which is answered with
revision `2025-11-25`. Tools are all it offers: no resources and no prompts.

Over HTTP a message is a `POST` with one message in it, answered with one JSON
object. Nothing is kept between two requests, so no `Mcp-Session-Id` is given
out and there is no stream to open. With revision `2026-07-28` the headers
`MCP-Protocol-Version`, `Mcp-Method` and `Mcp-Name` have to say what the
message says.
