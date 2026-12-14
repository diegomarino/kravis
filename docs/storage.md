# Storage

How Kravis keeps a workspace on disk or in a bucket. This document covers increments 1 to 3. Behavior lives in the ddduck model (`docs/ddd/`); this document covers how that behavior is stored.

## Principles

- **Files are the only source of truth.** There is no cache and no index: reads scan the files. A future index must be disposable and rebuildable from the files.
- **One record, one JSON file.** The file is readable in a diff and can be filtered with `jq`. Long text goes in a Markdown sidecar next to it.
- **Object-store semantics.** Every storage operation goes through five calls, so the same contract runs on a local folder and on an S3-compatible bucket such as Tigris:
  - `get(path)` returns the content and a version token, which names one write, not the content: writing the same bytes again gives a new token;
  - `create(path, bytes)` writes only if the path does not exist;
  - `replace(path, bytes, token)` writes only if the token still matches;
  - `delete(path, token)` removes the object only if the token still matches;
  - `list(prefix)` lists paths under a prefix.
  Nothing outside the connector assumes POSIX: no hard links, no `rename` and no `fsync` in the domain code.
- **No invariant needs several files to be written atomically.** Rules that span records are checked when writing, and any race left over is reported by `kravis check`.
- **Git, when present, is the history.** Kravis never commits and never depends on git.

## Layout

```text
<workspace>/
  kravis.json                       workspace ID and schema version
  config.json                       timezone and catalogs
  records/
    users/us_<key>.json
    organizations/org_<slug>.json
    people/pe_<slug>.json
    interactions/<yyyy-mm>/it_<yyyy-mm-dd>-<slug>.json   (+ .md)
    tasks/<yyyy-mm>/tk_<typeid>.json                     (+ .md)
    deals/dl_<slug>.json                                 (+ .md)
    projects/pr_<slug>.json                              (+ .md)
    notes/<yyyy-mm>/nt_<typeid>.json + .md
  keys/<kind>/<h0h1>/<hash>.json    deduplication keys
  events/<yyyy>/<mm>/<dd>/<instant>-ev_<typeid>.json   the change log
```

- A record's path is computed from its ID alone, with no lookup.
- Nothing is ever moved: closing or reopening a record only changes fields.
- Interactions are grouped by the month in which they occurred, which never changes. Tasks and notes are grouped by the month in which they were created, taken from the TypeID timestamp in UTC, so the folder never depends on the workspace timezone. A month folder gives a cheap scope for recent records.
- Civil dates used in IDs and in interaction folders are computed in the workspace timezone (`config.json`, an IANA zone such as `Europe/Madrid`), never in the machine's local zone. Instants are stored in UTC (RFC 3339). Changing the timezone only affects new records.

## Identifiers

| Type | Form | Example |
|---|---|---|
| User | `us_<key>`, with a free key; recommended `<name>-<holder>` when there are several holders | `us_diego-petalo`, `us_correo` |
| Organization | `org_<slug>` from the name | `org_petalo` |
| Person | `pe_<slug>`: from the display name if known, otherwise the local part of the email plus the first label of its domain | `pe_elena-ruiz`, `pe_e-ruiz-gruposierra` |
| Interaction | `it_<yyyy-mm-dd>-<slug>`: the date it occurred plus the subject, ASCII and truncated to about 40 characters | `it_2026-11-23-documentacion-data-room` |
| Task | `tk_<typeid>` (prefix + UUIDv7 in base32) | `tk_01jdx…` |
| Deal | `dl_<slug>`: the slug of the first party's ID, without its prefix; the next deal with that party gets `-2`, `-3`… with no warning. `deal create --slug <slug>` sets the slug instead, and an ID that is taken is `DEDUP_CONFLICT`, not `-2` | `dl_grupo-sierra`, `dl_grupo-sierra-2`, `dl_sierra-sale` |
| Project | `pr_<slug>` from the name | `pr_data-room` |
| Note | `nt_<typeid>` | `nt_01jdx…` |

- Slugs are lowercase ASCII with hyphens. On a collision the CLI adds `-2`, `-3`… and returns the `SIMILAR_EXISTS` warning with the existing ID, except for deals, where a second deal with the same party is normal.
- Kravis generates every ID, except a user's key, which is given at creation (`kravis user create <key>`, `init --user <key>`). An ID never changes afterwards: the name can be edited, but the ID cannot.
- Each type has exactly one ID form.
- A person can also be addressed by any of their emails wherever a person ID is accepted.
- Emails are compared trimmed and lowercased as a whole; domains lowercased, without a leading `www.`. Nothing else is rewritten (no removal of dots or `+tags`).
- Phone numbers are compared trimmed and with inner whitespace collapsed to one space, and stored that way; nothing else is rewritten, so `+1 202-555-0143` and `+1 202 555 0143` are two numbers. A person's phones have no key: two people may share a number, and a phone never stands for a person.
- Generic addresses and domains are a list in code: local parts such as `info`, `hello`, `contact`, `noreply`, `no-reply`, `support`, `sales`, `admin`, `team`, `office`; email providers such as `gmail.com`, `googlemail.com`, `outlook.com`, `hotmail.com`, `live.com`, `yahoo.com`, `icloud.com`, `me.com`, `proton.me`, `protonmail.com`, `gmx.com`. A generic address gives `GENERIC_ADDRESS`; a provider domain is never an organization's domain.
- Catalog values (statuses, party roles, purposes, lost reasons, channels, stages) are slugs: they are configuration, not records.

## Record format

```json
{
  "id": "tk_01jdx7v3k2f9q8w4e6r5t2y1u0",
  "holder": "org_petalo",
  "title": "Send the teaser to Elena",
  "status": "todo",
  "category": "open",
  "live": true,
  "assignee": "us_diego-petalo",
  "agent": "us_correo-petalo",
  "from": "it_2026-11-23-documentacion-data-room",
  "purpose": "follow-up",
  "due": "2026-11-28",
  "version": 3,
  "created_at": "2026-11-23T17:02:11Z",
  "created_by": "us_correo-petalo",
  "updated_at": "2026-11-24T09:15:40Z",
  "updated_by": "us_diego-petalo"
}
```

- Two-space indentation, one field per line, UTF-8 without escaping non-ASCII characters, and a trailing newline.
- Fields follow a fixed order per type: `id`, then the domain fields in schema order, then the metadata (`version`, `created_at`, `created_by`, `updated_at`, `updated_by`).
- Lists of references (participants, parties, subjects, related records) are sorted by ID.
- Empty fields are omitted: a missing field means empty, so adding an optional field to the schema leaves existing files untouched.
- Every record has `live`. Records with a status or stage also store its `category`. Kravis computes both on every write, and `kravis check` reports when they disagree with the catalog.
- Every write increments `version` and sets `updated_at` and `updated_by` from the actor.
- Unknown fields found on disk are kept when the record is rewritten. Agent input is decoded strictly instead (see `docs/cli.md`).

### Deals, projects and notes

Required fields are marked; every other field is omitted when empty.

| Type | Fields in order |
|---|---|
| Deal | `id`, `holder`, `name`, `pipeline` (required, `default`), `stage` (required), `category` (required), `holder_role` (required), `managers`, `lost_reason`, `parties`, `live`, then the metadata |
| Project | `id`, `holder`, `name` (required), `deal`, `related`, `live`, then the metadata |
| Note | `id`, `holder`, `subjects` (at least one), `live` (always `true`), then the metadata |

- A deal's `parties` is a list of `{"party": "<person or organization ID>", "roles": ["client"]}`, sorted by party. A deal's `live` is true while its category is `ongoing`. `lost_reason` is present only in the `lost` category.
- A project's `live` is false once it is closed.
- A task adds `project` or `deal` (its parent, never both) and `related`. A task in a project stores no deal: it takes it from the project.
- A recurring task adds `recurrence`, an RRULE of RFC 5545 without `DTSTART` such as `FREQ=MONTHLY;BYMONTHDAY=-1`, then `series`, the ID of the series' first task, and `series_start`, that task's due date and the rule's `DTSTART` in the workspace timezone, after `due`. Every task of the series stores both, so deleting any task, the first included, leaves the series computable.
- An interaction adds `deals` and `projects`.
- `related` and `subjects` hold person, organization, deal or project IDs, sorted.
- A person may add `phones`, after `emails`: a list of `{"number": "+1 202 555 0143", "extension": "12", "types": ["work", "cell"]}`, kept in the order given, the first being the main one. `extension` (1 to 10 digits) and `types` are omitted when empty. `types` are vCard 4.0 TEL types (RFC 6350): `work`, `home`, `text`, `voice`, `fax`, `cell`, `video`, `pager`, `textphone`, stored in that order without repeats; a phone with none gets no default. The number and the extension together identify a phone within the person, so a person has each pair at most once.
- A task, project, deal, interaction or note may add `tags`, a sorted list without repeats of lowercase words joined by hyphens. It comes right before `live`, and in a task last, after `related`. People, organizations and users have no tags.

### Sidecars

- Long text lives in `<id>.md` next to the JSON file, and the file exists only when there is text. The text is an interaction's summary, a task's, deal's or project's description, or the content of a note (notes always have one).
- On write, Kravis writes the `.md` first and the JSON second. The JSON carries the version and confirms the write.
- `check` reports sidecars that have no JSON next to them, and a note without its sidecar. Other texts are optional, and nothing in the JSON says a sidecar should exist, so a missing one reads as no text. It does not try to tell who edited a file: it validates every record against the rules (format, catalogs, category and `live`, references that exist and share the holder, deduplication keys), so a correct edit made by hand is valid and a wrong one is reported. An edit made without Kravis is not logged, and `check` reports the gap only when the edit changes the record's version or removes it (The change log).

## Configuration

`kravis.json`:

```json
{ "workspace": "ws_<typeid>", "schema_version": 1 }
```

`config.json`:

```json
{
  "timezone": "Europe/Madrid",
  "catalogs": {
    "task_statuses": [
      { "name": "todo", "category": "open" },
      { "name": "in-progress", "category": "open" },
      { "name": "waiting", "category": "waiting" },
      { "name": "done", "category": "done" },
      { "name": "canceled", "category": "canceled" }
    ],
    "pipelines": {
      "default": {
        "stages": [
          { "name": "prospect", "category": "ongoing" },
          { "name": "engaged", "category": "ongoing" },
          { "name": "closing", "category": "ongoing" },
          { "name": "won", "category": "won" },
          { "name": "lost", "category": "lost" }
        ]
      }
    },
    "purposes": ["follow-up", "ping", "expand", "intro", "prepare"],
    "channels": ["email", "meeting", "call", "message"],
    "party_roles": ["client", "counterparty", "advisor", "lender", "investor", "buyer", "seller"],
    "lost_reasons": ["price", "timing", "competitor", "no-decision", "ghosting", "fit", "other"]
  }
}
```

- `init` writes these defaults, and each workspace may edit them. The MVP has the single pipeline `default`, and every deal stores its `pipeline`, so more pipelines can be added later without a migration.
- Catalog lookups always go through "the configuration for holder H". In the MVP that call returns the workspace configuration, so per-holder configuration can be added later without touching callers.
- The timezone, the workspace ID and the schema version are always workspace-wide.
- `catalogs.tags` is optional and `init` does not write it. Absent or null, any tag is allowed; a list, such as `"tags": ["one-off", "recurring"]`, allows only those tags, and an empty list allows none.
- `inherited_tag_prefixes`, next to `timezone`, is optional and `init` does not write it. It lists the prefixes of the tags that a create copies from the record's parents (see `docs/cli.md`, Tags), such as `"inherited_tag_prefixes": ["ent-"]`; absent, null or empty, nothing is copied. A prefix is lowercase words joined by hyphens with a final hyphen, and is not repeated: any other makes `config.json` invalid. A release older than this key ignores it and copies nothing.
- A catalog value removed while records still use it stays on those records. `check` reports it, per holder, and the next edit of the record must replace it. A task's purpose is the exception: it never changes, so a purpose in use is grandfathered and `check` does not report it.

## Writes and concurrency

- **Create** uses `create`, which writes only if the path does not exist.
- **Update** reads the record, applies the change, and writes with `replace`, conditional on the version token it read. If the record changed in between, Kravis rereads and reapplies the change, up to 3 attempts. If it still conflicts, it fails with `VERSION_CONFLICT` (exit code 4).
- The local filesystem connector writes to a temporary file, then takes an exclusive lock (`flock`) on the record's folder, checks that the version is unchanged and renames the file into place; a delete checks and removes under the same lock. Two writers of the same folder, in one process or in several, take turns, so neither can overwrite a change the other just made. The lock is on the folder itself, so the workspace gets no lock files, and it is released when the write ends. Reads take no lock: a rename is atomic. The S3 connector needs no lock on writes: the server checks their conditions (see A workspace in a bucket).
- A local folder on a mounted bucket, a tigrisfs, geesefs, goofys, s3fs or mountpoint-s3 mount, serves only to read. On Linux Kravis finds out when it opens the folder, from the file system type in `/proc/self/mountinfo`; every write there then fails with `STORAGE_UNAVAILABLE` before it touches anything: creates, updates and deletes alike, and the hint names the `s3://` URL the folder shows (for s3fs and mountpoint-s3, whose mount does not name the bucket, the form `s3://<bucket>/<prefix>`). A folder on any other FUSE file system, such as sshfs, gocryptfs or rclone (whose mount does not say whether its remote is a bucket), is written as any folder, and so is a FUSE folder whose type cannot be read. On macOS a bucket mount looks like any other macFUSE or FUSE-T mount, so Kravis refuses every write on any FUSE mount there, with a hint that names the form `s3://<bucket>/<prefix>`: a refused write costs a hint, and a write through a bucket mount could lose a change. As a last resort, a create that finds no hard links (`EPERM`, `ENOTSUP`, `ENOSYS`) fails the same way, with a hint that names the form `s3://<bucket>/<prefix>`.
- **Delete** checks that no record refers to the target, reads the tokens of its sidecar and of the keys that point to it, then removes the JSON file with `delete`, conditional on the version token it read, and then the sidecar and those keys, each conditional on the token read before. A target that changed in between fails with `VERSION_CONFLICT`. If something refers to the target, it fails and lists the referring records.
- Once the JSON file is gone, a create may reuse its path before the cleanup ends. What that create writes has new tokens, so the cleanup leaves it: a sidecar or key whose token changed is not the deleted record's.

### The change log

Every successful write of a record, a create, an update or a delete, leaves one event: a new JSON object with a name of its own, written with `create`, so writers never contend for it and no server is needed. The same tree works on a folder and in a bucket. See `docs/ddd/decisions/ADR-003-change-log.md`.

```json
{
  "at": "2026-11-24T09:15:40Z",
  "actor": "us_diego-petalo",
  "op": "update",
  "type": "task",
  "id": "tk_01jdx7v3k2f9q8w4e6r5t2y1u0",
  "holder": "org_petalo",
  "version_before": 2,
  "version_after": 3,
  "fields": ["status", "category", "live"]
}
```

- The path is `events/<yyyy>/<mm>/<dd>/<instant>-ev_<typeid>.json`: the UTC day of `at`, then `at` as `20261124T091540Z` (no colons, which some systems refuse in a name), then a TypeID, so names sort by time and never collide. A read of a date range lists only its folders (by day up to 31 days, by month up to a year), and reads only the files whose name falls in the range.
- `at` is the record's `updated_at` (to the second); a delete takes the time of the delete. `holder` is absent for people and organizations. A delete goes to `version_after: 0`, so a record deleted and created again keeps one chain. `fields` lists the names of the fields whose stored value changed, metadata left out, and `text` for the sidecar; a create lists the fields it set and a delete none.
- Order: the record first, then its event. If the event cannot be written the record stays, and the command warns `EVENT_NOT_WRITTEN`. A write that changes nothing writes no event.
- Events are never rewritten. Nothing reads them to write a record: the record files stay the only source of truth for the current state.
- `check` walks each record's chain: from its first event, each event starts at the version the previous one left, and the last leaves the record's current version (0 once deleted); a gap is `EVENT_MISSING`. It does not trust the order of the files, which concurrent writers and writes within one millisecond can mix, only that the versions link. A record created before the change log began (before its oldest event) has no events, or a first event above version 0, and that is no gap; one created since must have its create event. Writers may write while `check` reads, so a gap is read again, the record and the log, before it is reported. An event file that does not decode is reported, and the check goes on.
- A record changed or removed by hand, without Kravis, leaves a gap that `check` reports.
- `kravis log repair <id>` closes a record's gaps with events whose `op` is `repair`: one per gap, from the version the log leaves to the one it lacks, with no `fields`. They are new events, like the others; none is rewritten. See Recovery.

### Deduplication keys

A natural key is stored as a file that points to the record holding it:

```json
{ "key": "interaction|org_petalo|email:message:<message-id>", "record": "it_2026-11-23-documentacion-data-room" }
```

- The path is `keys/<kind>/<first two hex characters>/<sha256 of key>.json`.
- Creating a record with a natural key works in three steps:
  1. Kravis allocates the ID.
  2. It creates the key file with `create`.
  3. It creates the record with that ID.
- If the key file already exists, Kravis reads the record it points to and returns `existing`. If that record is missing because a previous attempt crashed between steps 2 and 3, Kravis creates it now with the ID stored in the key, so a retry completes the work instead of duplicating it. It rewrites that key file first, so the key's token is new and the cleanup of a delete of the record's earlier version leaves it.
- If the data sent contradicts the existing record, the result is a deduplication conflict (exit code 4).
- An update that adds an identifying value (an email, a domain, an identifying source reference) creates its key first; if the key already points to another record, the update fails with `DEDUP_CONFLICT` and writes nothing. Then it writes the record, and then it deletes the keys of the values it removed. An interrupted update can leave a key without its value or a value without its key; `check` reports both.
- A task's origin (interaction and purpose) never changes after creation, so its `task-origin` key never moves.
- A task of a series holds the `task-series` key `<series>|<due>`, which moves with its due date. Closing a recurring task creates the next task of the series with this key first and writes the close second, so a close that is repeated after a crash, or two closes at once, find that task instead of creating another, and a series is never closed without its next task: `check` needs no finding for it. A key whose task is missing, because a close crashed between the key and the task, is completed by the next close, as for any key.

| Kind | Key | Increment |
|---|---|---|
| `person-email` | each email of a person | 1 |
| `organization-domain` | each domain of an organization (generic email domains excluded) | 1 |
| `interaction-ref` | (holder, canonical identifying source reference) | 1 |
| `task-origin` | (interaction, purpose) | 1 |
| `task-series` | `<series>\|<due>`: the series and the due date of each of its tasks | — |
| `requests` | reserved for `--request-id` | — |

Increment 2 adds no key: deals, projects and notes have no natural key.

A person's phones add no key: they never deduplicate.

### Sources

The catalog of sources lives in code, because each source has its own behavior: the shape of its references, how they are made canonical, and which of them identify an interaction.

A reference is written `<source>:<kind>:<id>[@<scope>]`. The source and the kind run up to the second `:`. Only sources whose IDs are unique within an account take a scope, which starts at the first `@` after the ID, because those IDs contain no `@` and accounts do.

| Source:kind | `id` | Scope | Identifies an interaction |
|---|---|---|---|
| `email:message` | The Message-ID header without `< >`, as given by Gmail, Outlook (`internetMessageId`), Apple Mail or IMAP | — | Yes |
| `ical:event` | The iCalendar UID (Google `iCalUID`, Outlook `iCalUId`); for one occurrence of a recurring event, `<uid>/<start in UTC, RFC 3339>` | — | Yes |
| `granola:meeting` | The meeting ID | — | Yes |
| `slack:message` | `<channel ID>/<ts>` | — | Yes |
| `telegram:message` | `<chat ID>/<message ID>` | — | Yes |
| `gmail:message`, `gmail:thread`, `outlook:message` | The provider's ID | The account, required | No: a link back to the original |
| `drive:file`, `onedrive:file` | The file ID | — | No |
| `web:url` | The URL, with scheme and host lowercased and no fragment | — | No |

- Canonical form: the source, the kind and the scope are lowercased; the ID is kept as given, except for `web:url`. A reference that misses a required scope, or has a scope its source does not take, is refused with `INVALID_VALUE`.
- The same email seen through two tools (a Gmail connector and Apple Mail, or two users of the same holder) has one Message-ID, so it is one interaction. An agent whose tool cannot give the Message-ID records only the provider's reference, which does not deduplicate.
- Adding a source is one row in this catalog and changes no record.
- An unknown source is accepted with the `UNKNOWN_SOURCE` warning. It identifies an interaction only by exact equality of the reference, and its shape is not validated.
- Kravis stores references and summaries, never a copy of the original content.

## A workspace in a bucket

With `KRAVIS_WORKSPACE=s3://<bucket>/<prefix>`, the workspace lives in an S3-compatible bucket, such as Tigris, and several processes on several machines can write to it at once without losing changes. The layout and the file format are the ones above, with every path under `<prefix>/`: a workspace copied as it is from a folder to a bucket, or back, keeps working. The variables are in `docs/cli.md`, Workspace.

The five calls map to S3 requests, and nothing is locked:

| Call | Request | A failed condition |
|---|---|---|
| `get` | `GetObject` | 404 is `NOT_FOUND` |
| `create` | `PutObject` with `If-None-Match: *` | 412 or 409: the object exists |
| `replace` | `PutObject` with `If-Match` and `If-Unmodified-Since` | 412 or 409: the token does not match; a missing object is not found |
| `delete` | `HeadObject`, then `DeleteObject` with `If-Match` | the token from the `HEAD` differs, or 412: the token does not match; a missing object is not found |
| `list` | `ListObjectsV2`, every page | — |

- Every object is written with one `PutObject`, never multipart, so its ETag is the MD5 of its content.
- The version token is the ETag and the `Last-Modified` time. The ETag alone would not name a write: the same bytes written again have the same ETag. A write reads its own `Last-Modified` with a `HEAD`, so the token it returns is the one a later `get` returns. `Last-Modified` has a resolution of one second: an object deleted and created again with the same bytes within the same second keeps its old token, and the cleanup of that delete could remove it. `kravis check` reports what that leaves behind. See `docs/ddd/decisions/ADR-002-s3-version-token.md`.
- Tigris checks `If-Match` on a `DELETE` but ignores `If-Unmodified-Since`, so a delete compares the whole token with a `HEAD` first. That leaves a window of milliseconds between the `HEAD` and the `DELETE`: an object written again with the same bytes in that window can still be deleted.
- A failed condition (412) or a conflicting write (409) is never retried by the connector: the update loop rereads and reapplies, as on a folder. Server errors and throttling (429, 503 `SlowDown`) are retried by the AWS SDK with backoff. Anything else that fails, such as the network or a timeout, is `STORAGE_UNAVAILABLE`, retryable. Credentials the bucket refuses (401 or 403) are `STORAGE_UNAVAILABLE` with `retryable: false` and a hint about the credentials: waiting never fixes them.
- A write whose response is lost, by a timeout or a reset, is sent again by the AWS SDK, and the bucket may have applied the first one: the second then fails its condition against its own write. Every `create` and `replace` carries a random nonce, the same in each attempt, as the user metadata `x-amz-meta-kravis-write`. When one that was sent more than once fails its condition, the connector reads the object's metadata with a `HEAD`, and if it holds the call's nonce, the write was its own: it succeeds, and the record's write leaves its event. An object another writer put, even with the same bytes, has another nonce or none, and the call fails as before. A folder never sends a call twice, so it never meets this.
- `list` leaves out keys that end in `/`, the folder markers tigrisfs creates, and the temporary files of the local connector.
- A read that scans records fetches them in parallel, up to `KRAVIS_S3_CONCURRENCY` at a time.

### Consistency

- Tigris checks a condition against the latest version of the object as its bucket's location type allows. A Single-region or Multi-region bucket is strongly consistent everywhere. A Global or Dual-region bucket is strongly consistent only within one region, so writers in several regions need a Single-region or Multi-region bucket. This is a requirement: on a Global bucket, two writers served from different regions can both pass a condition and lose a change. Tigris reports the type: `GetBucketLocation` returns `global` for a Global bucket, and every write to one returns the `GLOBAL_BUCKET` warning. Reads do not check, since they cannot lose a change. A Dual-region bucket is not detected.
- A tigrisfs mount of the bucket can be used to read the workspace (`grep`, `jq`, `diff`), never to write it: tigrisfs does not keep the conditions, and Kravis refuses to write there. Reading through it while others write is safe: Kravis uploads each object whole with one `PutObject`, so a file reads as its old or its new content, never half of each. Its cache may show what the API wrote up to a minute late, and a read across many files is not a snapshot: a record and its sidecar or its key can come from different moments, as in a local folder. That loses no data. For a consistent view, run `kravis` on the `s3://` URL.

### Using an S3 or Tigris bucket, step by step

1. **Create the bucket.** On Tigris, make it Single-region (one region code, such as `fra`) or Multi-region (`eur`, `usa`), not Global, when writers can be in different regions (see Consistency). Kravis warns with `GLOBAL_BUCKET` on every write to a Global bucket.
2. **Create a key** limited to the workspace's prefix. Kravis needs `GetObject` (it also covers `HeadObject`), `PutObject` and `DeleteObject` on the prefix, and `ListBucket` and `GetBucketLocation` on the bucket. For the prefix `acme/` of `team-crm`:

   ```json
   {
     "Version": "2012-10-17",
     "Statement": [
       { "Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"],
         "Resource": "arn:aws:s3:::team-crm/acme/*" },
       { "Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetBucketLocation"],
         "Resource": "arn:aws:s3:::team-crm" }
     ]
   }
   ```

   Tigris refuses a policy with a condition on `s3:prefix`, so the key can list the names of the whole bucket, though it reads and writes only under the prefix. To hide the other names too, give the workspace a bucket of its own.

   Without `GetBucketLocation`, Kravis works and only skips the `GLOBAL_BUCKET` check.
3. **Set the environment.** Credentials come from the AWS SDK's standard chain and never touch the workspace, the output or the `--verbose` log:

   ```sh
   export KRAVIS_WORKSPACE=s3://team-crm/acme
   export AWS_ENDPOINT_URL_S3=https://t3.storage.dev   # or KRAVIS_S3_ENDPOINT
   export AWS_REGION=auto
   export AWS_ACCESS_KEY_ID=…  AWS_SECRET_ACCESS_KEY=…
   ```

   To keep the keys off the disk, either run Kravis under a secrets manager that injects them into that process only (`op run -- kravis …`, `doppler run -- kravis …`, `infisical run -- kravis …`), or give a profile a `credential_process`, a command that prints them, and set `AWS_PROFILE`:

   ```ini
   # ~/.aws/config, or the file in AWS_CONFIG_FILE
   [profile kravis]
   credential_process = /usr/local/bin/my-secrets aws-creds kravis
   ```

4. **Create the workspace** once: `kravis init --timezone Europe/Madrid --organization "Acme" --user ana`. Every machine then sets the same `KRAVIS_WORKSPACE` (or passes `--workspace s3://team-crm/acme`) and stores its own actor with `kravis workspace --set-actor <user>`. To move an existing folder instead, copy its files as they are under the prefix: the format is the same.
5. **Check** with `kravis workspace`, which prints `"connector": "s3"`, `"location": "s3://team-crm/acme"` and where that came from, and then with `kravis check`.
6. **Read through a mount**, if you want one: mount the bucket with tigrisfs, read it with `grep` or `jq`, and keep every write on the `s3://` URL. A write through the mount fails with a hint: on Linux it names the URL, and on macOS, where every FUSE mount is refused, the form `s3://<bucket>/<prefix>`.

When something fails:

| What you see | What it means | What to do |
|---|---|---|
| `VERSION_CONFLICT`, exit 4, retryable | Other writers kept changing the record during 3 attempts | Run the same command again |
| `STORAGE_UNAVAILABLE`, exit 5, retryable | The network, a timeout or the server failed | Check the endpoint and the network, then retry |
| `STORAGE_UNAVAILABLE`, exit 5, not retryable, hint about credentials | The bucket refused the key (401 or 403) | Fix the credentials or the key's permissions |
| `STORAGE_UNAVAILABLE`, exit 5, hint about a mounted bucket | A write to a mounted bucket (on macOS, to any FUSE mount), or to a folder without hard links | Use the `s3://` URL from the hint |
| `GLOBAL_BUCKET` warning | The write went to a Global bucket | Move the workspace to a Single-region or Multi-region bucket |

### Personal data

- Removing a value, such as `--remove-phone` or `--remove-email`, rewrites the record, and `person delete` deletes it. Kravis keeps no other copy of the value in the workspace: the change log holds field names, never values.
- Copies outside the workspace's current files are not Kravis's to manage. A bucket with object versioning keeps the earlier versions of a record as noncurrent versions, and backups, synced copies and the git history of a workspace folder keep the files they captured, with the values removed since. Removing a value from them is up to whoever runs them.
- Kravis passes the endpoint (`KRAVIS_S3_ENDPOINT` or `AWS_ENDPOINT_URL_S3`) to the S3 client as given and does not check its scheme: an `http://` endpoint carries records unencrypted.

## Recovery

Stop other agents from writing to the workspace first. Each procedure was run in a scratch workspace.

### A stale deduplication key (`KEY_WITHOUT_VALUE`)

An interrupted update can leave a key file that points to a record that no longer has the value (see Deduplication keys). Until it is released, creating the rightful owner of that value fails with `DEDUP_CONFLICT`.

1. `kravis check` names the key file in `record` and the value in `message`, for example `person-email "b@example.com" points to pe_ana-test, which does not have it`.
2. Check ownership. Open the key file: `record` is the record the interrupted update was changing. `kravis person get <that record> --fields emails` must not list the value, and no other record may hold it (`grep -rlF '"<value>"' records`, which matches the whole JSON string, not a mention in a note or summary). If some record does hold it, the key is not stale: do not remove it, and `check` reports `VALUE_WITHOUT_KEY` or a conflict on that record instead.
3. Decide what the interrupted update meant. To finish it, repeat it: `kravis person update <record> --email <value>` (an organization's domain works the same). To abandon it, release the key: move the key file out of `keys/` (`mv <key file> <backup folder>`), never edit it by hand.
4. `kravis check` returns `[]` with exit code 0, and creating the rightful record works.

### A missing `config.json` in an initialized workspace

`kravis.json` is there but `config.json` is not: every command fails with `STORAGE_UNAVAILABLE`, `kravis check` reports `WORKSPACE_FILE_MISSING` for `config.json`, and `kravis init` refuses with `WORKSPACE_EXISTS`. `init` cannot rebuild the file, and the timezone and catalogs are not recorded anywhere else, so do not run it again.

1. Restore the file you had: from a backup, or from git if the workspace is a repository (`git checkout -- config.json`, or `git show <commit>:config.json > config.json`).
2. `kravis check` returns `[]` with exit code 0, and ordinary reads work again.

Without a copy, write `config.json` by hand in the format of Configuration above, with the original timezone: civil dates in IDs depend on it.

### A gap in a record's change log (`EVENT_MISSING`)

An event is lost (a write that warned `EVENT_NOT_WRITTEN`, an older binary, a record changed, removed or restored by hand or from a backup), and `check` reports `EVENT_MISSING` from then on: later writes, a delete among them, do not close the gap. The log cannot say what the missing writes changed; the repair only records that they happened.

1. `kravis check` names the record's file in `record` and its ID in `message`, for example `the change log of tk_… has a gap … to the current version 3`. The file may no longer exist, when the record was deleted since.
2. If the record itself is wrong (restored from an old copy, edited by hand), fix it first with Kravis: the repair leads the chain to the version the record has now.
3. With no other writer running (a write still on its way, or a second repair, could add a step twice), `kravis log repair <id>` writes one `repair` event per gap and lists them; `VERSION_CONFLICT` means the record changed while it read: run it again; `kravis log --id <id>` shows them in the record's history.
4. `kravis check` returns `[]` with exit code 0.

## Ready for later

- **Retention:** a retention period for the change log and a command that prunes it; `check` must then ignore what was pruned.
- **Index:** a disposable index, to be built when listing open tasks across all history becomes slow.
