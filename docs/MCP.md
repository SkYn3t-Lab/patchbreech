# For an AI assistant: `patchbreech mcp`

`patchbreech mcp` connects an AI assistant to your portal, the website that shows
your machines. You can then ask the assistant about your devices and, if you
allow it, have it install updates. It works with any assistant that supports the
[Model Context Protocol](https://modelcontextprotocol.io) (MCP).

(For one computer without a portal, use `patchbreech home mcp`:
[HOME.md](HOME.md), "As tools for an AI assistant".)

To connect an assistant:

1. Make a key for it in the portal, with only the permissions it needs.
2. Add patchbreech to the assistant's configuration.

There are two ways to connect. An assistant on your own machine starts
`patchbreech mcp` as a program. An assistant that runs somewhere else uses [the
portal's own address](#at-the-portals-own-address).

The assistant can do only what its key allows. When the portal refuses
something, the assistant is told why.

## A key with the least permissions

Make the assistant its own key, under **API keys** on your account page. A new key
has no access to anything.

1. To let it only look, give `read` on what it should see, such as `devices`,
   `vulnerabilities` and `overview`. Without any `write`, `install` or `restart`
   permission it can change nothing.
2. Add `jobs` at `read` if it should see jobs and their results.
3. Add `write` only for what it should do: `devices` to have a device check for
   updates, `install`, `restart`, and `jobs` to create and run jobs.
4. If it should handle only some devices, limit the key to chosen or tagged
   devices, and give the key an end date.

Save the key in a file that only you can read.

An assistant reads names, versions, job output and the activity record, which
machines and people wrote. Such text can try to trick it. The key limits the
harm: give `write` only if you will check what the assistant asks to run before it
runs.

## Starting it

You normally don't start it yourself; the assistant does, with this command:

```sh
patchbreech mcp --portal https://portal.example --api-key-file /etc/patchbreech/assistant.key
```

| Option | Environment variable | What it is |
|---|---|---|
| `--portal` | `PATCHBREECH_PORTAL` | The portal's address. It must be `https`, or `http` on the same machine. |
| `--api-key-file` | `PATCHBREECH_API_KEY_FILE` | A file that holds only the API key. |
| | `PATCHBREECH_API_KEY` | The key itself, instead of a file. It works but prints a warning: a file is safer. |
| `--ca` | `PATCHBREECH_CA` | An extra certificate authority to trust for the portal. |

The key is never given as an option, where other users of the machine could see
it. Redirects are not followed, so the key goes only to the address you give.

## Configuring an assistant

Where the configuration file is depends on your assistant. Many use this form:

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

An assistant on another machine, or in somebody's cloud, can use
`https://portal.example/mcp`. It needs only that address and a key:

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

The key is sent in that header with every request, never in the address. The
key's permissions, devices, end date and request limit per minute apply as usual,
and the portal's log records each request under the key's name. A request that
says it comes from another website is refused.

Some tools are missing here: the one that makes a token for adding devices, and
those that take a password. They use a file on the machine where the tools run,
which would be the portal's. Signing in with OAuth is not supported, so an
assistant that can only use OAuth cannot connect.

An assistant in somebody's cloud sends what it reads there. Give its key only what
you would share with them.

## The tools

A list answer gives `total` (the size of the whole list), `result`, and
`next_after` when there is more: ask again with `after` set to that value. You get
50 items unless `limit` says otherwise. An answer over 4 MB is refused with the
advice to ask for fewer. [The API](API.md) describes what each answer holds.

The "Needs" column shows which permission the key must have.

| Tool | Changes something | What it does | Needs |
|---|---|---|---|
| `key_info` | no | Shows what the key is and may do. | every key |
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
| `list_held` | no | The update names that are held back from installing. | `devices`: read |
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
| `cancel_run` | yes | Cancels a job run that no device has started. | `jobs`: write |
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
| `change_hold` | yes | Changes a hold's reason and when to review it. | `settings`: write |
| `release_hold` | yes | Removes a hold. | `settings`: write |
| `create_software_rule` | yes | Makes a rule about software. | `settings`: write |
| `delete_software_rule` | yes | Deletes a rule about software. | `settings`: write |
| `create_package_check` | yes | Makes a check tied to a package. | `scripts`: write |
| `delete_package_check` | yes | Deletes a check tied to a package. | `scripts`: write |
| `run_package_check` | yes | Sends a check to its devices again. | `scripts`: write |
| `create_vendor_release` | yes | Adds where a program that no package manager knows comes from. | `scripts`: write |
| `update_vendor_release` | yes | Replaces where a program comes from. | `scripts`: write |
| `delete_vendor_release` | yes | Deletes where a program comes from. | `scripts`: write |
| `apply_setup` | yes | Applies a setup document (see `export_setup`); with `dry_run`, only says what it would change. | `settings`: write, and what each section's page needs |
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

A token for adding devices is a secret, and whatever an assistant reads stays in
its conversation. So `create_enrollment_token` must be given a `file` on the
machine where the tools run. The token is written there, readable only by its
owner. The answer gives its ID, label, how many machines it may add, when it
ends and where it was written, but not the token. An existing file is not
overwritten, and then no token is made. A key limited to some devices cannot
change tags or make or read tokens ([API.md](API.md), "Changing the fleet").

A tool that changes something says so at the start of its description and is
marked as not read-only, so your assistant may ask you before using it. At most
120 calls are accepted per minute, four at a time.

If a change gets no complete answer, the tool says it is not known whether the
change was made: check before you try again. Canceling a call stops the waiting,
but not what the portal has already started.

## The protocol

This section is for people who write MCP clients. Both protocol revisions in use
are supported: clients that send `2026-07-28` with each request, and clients that
start with `initialize`, which get revision `2025-11-25`. Only tools are offered,
no resources or prompts.

Over HTTP, each message is one `POST`, answered with one JSON object. Nothing is
kept between requests, so there is no `Mcp-Session-Id` and no stream. With
revision `2026-07-28`, the headers `MCP-Protocol-Version`, `Mcp-Method` and
`Mcp-Name` must match the message.
