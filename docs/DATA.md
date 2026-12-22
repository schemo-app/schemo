# Data, sync and protection

## Local data

Everything lives in `~/.schemo` (or `$SCHEMO_DATA_DIR`): the SQLite database `app.db`, the sockets
for the browser extension and AI agents, and on Windows the native-messaging manifests and the web view profile.

SQLite is **not encrypted**. It holds request content, inline credentials and cookies in plaintext,
with restrictive file permissions where the platform has them; a copied database is readable.

The OS credential store (macOS Keychain, Windows Credential Manager, Linux Secret Service) holds:

- the account refresh token. Access tokens stay in memory. There is no SQLite fallback: without a
  credential store the session lasts until restart.
- publication passwords saved on this device, scoped to installation, server, account and
  publication, never synced.
- passphrases of client certificates, scoped to the installation. The settings keep only the host, the
  paths of the files and the name of this entry; the files are read for each request and never copied.

Secret variable values never appear in ordinary DTOs, logs, search or collection exports. An explicit
request export may include credentials, because it exports the complete request. MCP rules are in
[MCP.md](MCP.md).

## Sync

Linked workspaces sync with the server over `sync/v1` (content) and `history/v1` (records and
collection runs). The client owns local storage and the engine; the server owns authorization,
versions and conflicts.

What syncs: collections and requests, environments and variables, cookies, workspace metadata,
history and runs. What stays: settings (client certificates among them), drafts, window session,
local retention, and where a collection's OpenAPI description is read from (a path or an address).

What that description said at the last update travels in the collection's row, gzipped, so every
device and member updates the collection from the same history. It holds the description's own
content and the ids of what it made, never what a person typed, and is not part of exports,
published pages or MCP.

History records reference the sender by account ID. Team history resolves the current member name,
falling back to email; names and emails are not copied into records. Older records without an ID
have an unknown sender.

### Engine

- **One registry.** Every synced kind is one entry (`syncKinds` in `db/sync_data.go`):
  its parent kind, whether the parent is required, its natural key, its secret fields. Queueing,
  pushing, applying, versions and tombstones are written once for all kinds.
- **Outbox.** A local write and its `sync_queue` row commit in the same transaction. The queue
  references the entity, not a copy, so the latest row state is what goes out. Pulled changes never
  enter the queue.
- **Versions.** Each entity carries the last server version the device knows. A push succeeds while
  that base still matches; otherwise the server keeps its version and returns it to the losing
  device. Conflicts never become client state.
- **Deletions** are tombstones. Retention pruning is local and never propagates, and a record whose
  upload or deletion is still queued is not pruned; a person deleting synced data does propagate.
  Clearing the whole history is one stored moment instead of a queue entry per
  record: the next round deletes everything up to it on the server, also what this device never read.
- **A collection still in use comes back.** When a workspace is read to its end and a live request or
  folder stands in a collection another device deleted, the collection is restored and pushed; it is
  the only place the row can be drawn, and the server refuses a row without its parent.
- **Live updates.** A linked workspace keeps a stream open that only says newer content or history
  exists. Data still arrives through the normal pull, so there is one apply path; a missed signal is
  caught by the next round.
- **Pause** is one setting of the device, for every workspace and account: while it is on, no round
  runs and no stream is open.
- **Cursors** advance in the same transaction as the data they cover. Retries are idempotent.

### Secrets and permissions

The wire tells an empty secret from a withheld one, so a device without access cannot overwrite a
value it never saw. The server decides who reads secrets (`secrets:read`) and redacts before
answering; that is access control, not encryption. A device can stop sending secret values and run
results; that affects future uploads only.

Read-only workspaces accept remote updates and push nothing shared. Edits made before the role changed
are parked: they stay on the device, shown as not sent, and go out when the right to write returns. The
server enforces roles and plan limits on every call.

Only a refusal of the refresh token itself ends the session. A server that is down, overloaded or
answers with something else is retried.

Signing in to another account removes the first one's workspaces only when the server holds them whole.
One with drafts, withheld secrets, held-back runs, unsent changes or history is shelved until its
account returns, and the other account neither sees nor syncs it. A member of the same remote workspace
gets a copy of its own: the server gives the rows the same ids for both, so the rows of the shelved copy
stand under prefixed ids until it is taken back (`db/shelf.go`). Signing out with the wipe removes the
account's copies and leaves the others'.

History keeps the server's retention; a device keeps a smaller window and loads older records on
demand without adding them to its synced window. The window is counted for each source apart, so a
recorded browser does not push out the requests sent by hand.

## Transport and cloud storage

Account and cloud connections require verified HTTPS; plain HTTP only for explicit loopback during
development. This is independent of the request editor's TLS settings, so turning verification off
for a user request never weakens account security.

The server encrypts private content before it reaches PostgreSQL: sync payloads, publications,
history records and bodies, script reports, collection runs. Metadata needed for filtering, sync,
quotas and retention stays readable. The server can decrypt it: this is **encryption at rest**, not
end-to-end. Keys can be rotated.

Not protected against: a compromised running service or its keys, a copied local database, content
already exported. Full local database encryption is not implemented; if it is ever needed it should
be database-level (WAL, temp files, backups, search, every platform), not per-field.
