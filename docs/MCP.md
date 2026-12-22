# MCP

Schemo exposes its desktop data and request pipeline to MCP clients through a local MCP server that agents start by themselves.

## Connect

Turn on **Settings → MCP server**. Schemo finds the supported agents on this computer and adds itself to their user-level configs; an agent that is already open has to be restarted. A switch beside each agent disconnects it, and turning the server off removes the entries. The list is checked at startup and whenever the section is opened, so an agent installed later is connected too, and the entries follow the app when it moves.

An agent counts as installed when its program is on the computer and has been started once; a settings folder left by an uninstalled one does not. An app unpacked from an archive counts too, once it has registered itself with the system: on Windows and Linux by the links it opens, on macOS through Spotlight. **Claude** is one row for the desktop app and Claude Code: they read different files, and Schemo keeps both. Entries for single folders that point at the local address older versions served are removed, because Claude Code would prefer them to the new one; a project's own `.mcp.json` is not touched.

Supported agents: Claude, Codex, Cursor, VS Code, Windsurf, Zed, Gemini CLI, Copilot CLI, OpenCode, Qwen Code and Kiro. For any other agent, **Another agent → Copy** gives the configuration to paste.

The entry is always named `schemo` and starts the app's binary:

```json
{ "command": "/path/to/schemo", "args": ["mcp", "claude"] }
```

Edits keep the rest of the file, comments included. A config that cannot be read or edited safely is left as it is, and the agent's row says why.

## How it works

`schemo mcp [agent]` speaks MCP on stdio and passes calls to the running app through `mcp.sock` in the data folder, a socket only this user can open. There is no port and no access token. The process does not depend on the app being open: tools appear when Schemo starts, and calls made without it answer that Schemo has to be opened.

## Permissions

- Reading is always available for the workspaces selected in settings.
- Sending is optional and independent of editing. When enabled, `send_request` uses the normal request pipeline, inherited authorization and history. It sends in the active environment, or in the one named by `environment`: variables are read from and captured into that environment, and the one selected in the app does not change. Sends are attributed to the agent.
- **Edit saved data** is off by default. Enabling it allows creation, modification, movement and deletion in the selected workspaces.
- **Ask before sending** requires confirmation in the application, which names the environment; the send goes to that environment even if another is selected before the answer. Unanswered sends expire after two minutes. This setting does not confirm edits. The confirmation shows the request as saved; its pre-request scripts run after the answer and can change the method, address and content, or send requests of their own with `pm.sendRequest`.

Permissions are checked on each call. Disabling an operation withdraws its tools. Workspace roles are still checked by the normal storage transactions, and the cloud enforces its own permissions and plan limits.

“All workspaces” means local workspaces and cloud workspaces visible to the currently signed-in account. Cached ids from another account do not grant access. Pending send approvals recheck the account scope and permissions before execution.

Connections belong to this desktop installation, not to an individual cloud account: connected agents follow the current account and the selected workspace policy. Calls from an agent that was disconnected in settings are refused even while it is still running.

## Tools

There are 20 tools with both sending and editing enabled, 7 with sending alone, and 6 with neither.

| Tools | Purpose |
| --- | --- |
| `workspaces` | Discover workspace ids and names |
| `collections`, `get_collection` | Read collections and folders, including descriptions, saved authorization and request lists |
| `requests` | List saved requests or read one request, including saved authorization, description, query parameters and environment pin |
| `environments` | Read a workspace's environments, globals, variables and active environment |
| `history` | Read recent history or a saved response |
| `send_request` | Execute a saved request through the application |
| `create_collection`, `update_collection`, `delete_collection`, `move_collection` | Manage collections and nested folders |
| `create_request`, `update_request`, `delete_request`, `move_request` | Manage saved HTTP requests without executing them |
| `create_environment`, `update_environment`, `delete_environment` | Manage environments; creation selects the new environment in that workspace |
| `set_variable`, `delete_variable` | Set a variable by name or delete it by id, in an environment or workspace globals |

Personal and team workspaces use the same tools. New workspace operations require an explicit `workspace` id and do not switch the desktop's workspace. Source and destination ids must belong to that workspace.

Request edits are partial: omit a field to keep it unchanged. Scripts, files and disabled headers are preserved unless an editable field explicitly replaces their associated data. The `auth` field replaces saved authorization; omit it to preserve the current configuration, or use `type: "inherit"` to inherit from the parent collection. Collection authorization can be changed with `update_collection`. Request bodies can be edited as raw text, JSON or XML; local file reads and uploads are not exposed.

`set_variable` preserves an existing variable's secret kind. Set `secret: true` to create a secret; its value is not returned.

## Data protection

- Secret environment values are withheld; known secret values are masked in request and history text.
- Saved inline API credentials are readable, including request and collection authorization and stored header values. MCP access to a workspace therefore grants access to inline credentials stored there. Use secret variables when their values must remain hidden from the agent.
- Authorization fields preserve `{{variable}}` references; reading a request does not resolve them. Known secret-variable values are masked even when embedded in saved authorization or headers.
- Masked values cannot be written back as request content or variable values.
- Response bodies are masked before truncation to 256 KiB.
- Mutation results contain ids, not private request payloads.

The desktop refreshes affected workspace data after MCP edits. Normal storage writes enqueue changes for synchronization.

Application account credentials and OS credential-store entries are not exposed through tools. No local filesystem access, arbitrary script execution or remote MCP listener are provided.
