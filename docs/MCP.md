# For an AI assistant: `patchbreech mcp`

`patchbreech mcp` lets an AI assistant look at a portal and, if its key
allows, act on it. It speaks the
[Model Context Protocol](https://modelcontextprotocol.io) on standard input
and output, so an assistant that runs local MCP servers starts it itself.

(On one computer without a portal it is `patchbreech home mcp`:
[HOME.md](HOME.md), "As tools for an AI assistant".)

It is a client of [the API](API.md) and of nothing else. It reads no
database and holds no permission of its own: what its key may not do, the
portal refuses, and the assistant is told why in the portal's words.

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
| `check_device` | yes | A device refreshes its lists and reports. | `devices`: write |
| `install_updates` | yes | Installs on one device. | `install`: write; `restart`: write to restart |
| `restart_device` | yes | Restarts a device. | `restart`: write |
| `create_job` | yes | Makes a job or a policy. | `jobs`: write, and what the job does |
| `job_action` | yes | Runs, approves, skips, enables or disables one. | `jobs`: write, and what the job does |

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
