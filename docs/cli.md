# CLI contract

The contract of the `kravis` command for agents, scripts and people. This document covers increments 1 to 3. All domain logic lives in the Go library; the CLI is a thin layer over it, and a future MCP server will be another thin layer over the same library and schemas.

## Shape

```text
kravis <type> <verb> [arguments] [flags]
kravis init | workspace | schema [type] | check
kravis search <text>
kravis changes --since <instant>
kravis log
```

- The core verbs, uniform across types, are `list`, `get`, `create`, `update` and `delete`.
- A transition that has rules gets its own verb next to its type, and `update` cannot bypass it. These are `task status`, `deal stage`, `deal party add/remove` and `project close/reopen`.
- There are no composite operations, except `project close --cancel-tasks`, which is safe to repeat after a partial failure. Recording an interaction and its follow-up takes two calls, and each one is safe to repeat.

## Workspace

- Kravis works on the workspace given by `--workspace <folder | s3://…>`, then by `KRAVIS_WORKSPACE`, or else on the nearest folder holding `kravis.json`, from the current folder upwards. The flag and the variable take the same values; a relative folder is taken from the current one. An empty `--workspace`, or an `s3://` URL without a bucket, fails with `INVALID_VALUE` (exit code 2). Outside any workspace, every command except `init` fails with `STORAGE_UNAVAILABLE` and a hint. There is no default workspace in the local configuration: to keep one, export `KRAVIS_WORKSPACE` in the shell profile.
- `init` creates the workspace in `--workspace`, then in `KRAVIS_WORKSPACE`, or else in the current folder. It never searches the folders above.
- `kravis workspace` prints the workspace in use: its ID (`workspace`), its `connector` (`local` or `s3`), its `location` (the folder or the `s3://` URL) and its `source` (`flag`, `environment` or `search`), and the resolved `actor` (see Identity and holder), or `null` when there is none. It needs no actor and never prints credentials. An actor that is given but not live still fails it with `ACTOR_NOT_LIVE`, whose hint names `--set-actor`.
- `KRAVIS_WORKSPACE=s3://<bucket>/<prefix>` puts the workspace in an S3-compatible bucket, such as Tigris: `kravis.json` is `<prefix>/kravis.json`, and no folder is searched. `init` with such a URL writes the workspace there and fails with `WORKSPACE_EXISTS` when a different one is already there. Several machines can write to the same bucket at once (`docs/storage.md`, A workspace in a bucket). The local configuration maps the workspace ID, not its location, so `workspace` shows the same actor.

  | Variable | Default | Meaning |
  |---|---|---|
  | `KRAVIS_S3_ENDPOINT` | `AWS_ENDPOINT_URL_S3`, then `AWS_ENDPOINT_URL`, then AWS's | The S3 endpoint; for Tigris, `https://t3.storage.dev` |
  | `AWS_REGION` | `auto` | The region |
  | `KRAVIS_S3_PATH_STYLE` | `false` | `true` sends the bucket in the path instead of the host name |
  | `KRAVIS_S3_CONCURRENCY` | `64` | How many objects a read fetches at once |
  | `KRAVIS_S3_TIMEOUT` | `10s` | The limit of each request |

  Credentials come from the AWS SDK's standard chain: `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, a profile (`AWS_PROFILE`), `credential_process`, and so on. Kravis never writes them to disk, to its output or to the `--verbose` log. A bad value of these variables fails with `STORAGE_UNAVAILABLE`.

## Identity and holder

- Every write needs an actor. Kravis takes it from `--actor <user>`, then `KRAVIS_ACTOR`, then the local configuration: `$XDG_CONFIG_HOME/kravis/config.json`, by default `~/.config/kravis/config.json` on macOS and Linux (not Go's `os.UserConfigDir`, which points to `~/Library/Application Support` on macOS). It maps each workspace ID to its default actor, `{"workspaces": {"ws_…": {"actor": "us_…"}}}`. It belongs to a person on a machine, never to the workspace. A write without an actor fails with `MISSING_ACTOR` (exit code 2) and a hint naming both options. Reads need no actor.
- The actor must exist and be live. In the MVP the actor is declared rather than authenticated: it serves attribution and auditing, and it is not a security control.
- A work record (deal, project, task, interaction and note) takes its holder from the actor, so there is no `--holder` flag on writes.
- An actor can only write the work records of its own holder: an update, transition or delete of another holder's record returns `NOT_FOUND`, also with `--all-holders`, which only widens reads.
- A read made with a declared actor is limited to the actor's holder, and the response states that filter: a `list` returns only that holder's work records, and a `get` of another holder's record returns `NOT_FOUND`. `--all-holders` removes the limit. A read without an actor is not limited. People, organizations and users are shared and never filtered.
- `kravis workspace` prints the resolved actor as `actor`: its `id`, where it came from (`source`: flag, environment or configuration) and its `holder`, or `null` when there is none. `kravis workspace --set-actor <user>` stores a live user as this workspace's default actor in the local configuration, and then prints the actor later commands will use: `--actor` and `KRAVIS_ACTOR` still win over it.

## Output

- Outside a TTY, every command prints exactly one JSON object, compact and on one line, including `--version` and usage errors such as an unknown command or flag (exit code 2, nothing on stdout). Only `--help` prints text for people. On a TTY it prints tables meant for people; `KRAVIS_OUTPUT=json` or `--output json` forces JSON there. `json` is the only value `--output` accepts; any other is `INVALID_VALUE` with `details.allowed: ["json"]`.
- An unknown command is `INVALID_VALUE`; `UNKNOWN_FIELD` is only for an unknown flag or field.
- `kravis --version` prints `{"data":{"version":"0.2.0"}}`, without the leading `v`, and `dev` only when no version is known. The version is the one injected at build time, else the module version from the build info (`go install …@vX.Y.Z`), else `dev`.
- Data goes to stdout and errors to stderr, so an error is never mixed with data in a pipe.
- `--verbose`, or `KRAVIS_LOG=debug`, logs what Kravis does on stderr; stdout stays the one JSON object.

Success:

```json
{
  "data": { "...": "..." },
  "outcome": "created",
  "warnings": [{ "code": "SIMILAR_EXISTS", "message": "…", "details": { "id": "pe_elena-ruiz" } }]
}
```

- `data` is always present and never `null`: an empty list is `[]`.
- `warnings` appears only when there are warnings.
- `filters` appears only on reads. A list echoes in it every filter it applied, with the values after normalization (a person's email as its `pe_…` ID, a date as the instant it bounds): the holder limit as `holder`, the live-only default as `live: true`, and each flag the caller gave under its name with underscores (`due_before`, `initiated_by`, `with_agents`, `related_to`; `type` on `search`; `channel`, `party`, `stage`, `category` and the rest as they are). A flag that is off or absent is not listed, and neither are `holder` without a limit and `live` with `--all`, a `--stage` or a `--category`. A `get` states only the holder limit. For example, `kravis interaction list --channel email --participant e.ruiz@example.com` has `"filters": {"channel": "email", "holder": "org_acme-example", "live": true, "participant": "pe_elena-ruiz"}`.

- **Writes** (`create`, `update`, transitions, `delete`) return `outcome`:
  - `created` for a new record;
  - `existing` when a create found the same natural key and created nothing;
  - `updated` when something changed;
  - `unchanged` when nothing changed and the version was not bumped;
  - `deleted`.
  `data` holds the type's compact view plus the fields the write touched. `--fields a,b` and `--full` widen it. For `existing`, `unchanged` and `deleted` it holds the compact view (of the record as it was, for `deleted`), widened by `--fields` and `--full`; an `existing` task also shows the fields a `created` one shows for it (`from`, `purpose`, its parent and `related`, and its `description`).
- **`get`** returns the compact view. `--fields a,b` and `--full` widen it as they do for writes.
- **Lists** return the compact view of each record in `data`, an array. `total` and `next_cursor` sit beside `data`:
  - `total` counts the filtered set the caller sees, at the time of the call.
  - `next_cursor` is always present, and `null` on the last page. It is an opaque, stateless keyset cursor (the last sort value, the ID, and a fingerprint of the filters and order) that `--cursor <next_cursor>` continues. A cursor that is corrupt, or does not match the filters or order, is `INVALID_VALUE` with `details.field: "cursor"`.
  - `--count` returns no records: `data` is `[]` and `next_cursor` is `null`, with `total` and `filters` as without it. It answers "how many" without fetching the list.
  - At most 50 records come by default. `--limit <n>` changes it, and `--limit 0` returns them all; there is no maximum. A negative or non-numeric `--limit` is `INVALID_VALUE`, and so is `--limit 0` with `--cursor`.
  - A record whose own sort value crosses the cursor between two pages may be skipped or repeated.
  - Lists show only live records by default; `--all` or an explicit category includes the others.
  - Every list takes `--updated-since <instant>` and `--updated-before <instant>`, on `updated_at`, `--created-since <instant>`, on `created_at`, and `--updated-by <user>` and `--created-by <user>`, both repeatable with OR between the users of one flag. They combine with AND with the list's other filters and the holder limit. `--updated-since` and `--created-since` keep the records at or after the instant, and `--updated-before` the records before it. `filters` shows each instant in UTC (`"updated_since": "2026-11-30T08:00:00Z"`) and each list of users as given. A cursor of a list with a relative instant continues it later, from where it stopped. `updated_by` is only the record's last author: a record whose last change is by another user is not returned by `--updated-by` for an earlier one.
  - An instant is an RFC 3339 time (`2026-11-30T08:30:00+01:00`), the same without the offset or the seconds (`2026-11-30T09:00`, read in the workspace timezone), a date (`2026-11-30`, its midnight in the workspace timezone), or a whole number of hours or days back from now (`12h`, `7d`; a day is 24 hours). Any other value is `INVALID_VALUE` with `details.field` (the flag), `details.value` and a hint that shows the forms.
- Each type has a fixed default order, declared in `kravis schema`, with the ID breaking ties:
  - users, organizations and people by name, compared as its slug (lowercase ASCII without accents, the same transformation that makes IDs), so the order is the same on every machine. A person without a name uses its smallest email (the emails are a sorted list), else its ID; a user without a name uses its ID. Both are compared the same way;
  - deals by name, compared as its slug; a deal without a name uses its ID;
  - projects by name, compared as its slug;
  - interactions by `occurred_at`, newest first;
  - tasks by `due`, soonest first, with tasks without a due date last;
  - notes by `created_at`, newest first;
  - `search` hits by `updated_at`, newest first (see [Search](#search)).
  - `changes` rows by `updated_at`, oldest first (see [Changes](#changes)).

Error (stderr):

```json
{
  "error": {
    "code": "INVALID_VALUE",
    "message": "status 'pending' is not in the task status catalog",
    "details": { "field": "status", "allowed": ["todo", "in-progress", "waiting", "done", "canceled"] },
    "retryable": false,
    "hint": "use one of the allowed values"
  }
}
```

`message` and `hint` are in English. `hint` is present only when `details` does not make the next step obvious.

- A call reports one error. An error never carries `warnings`.
- `retryable` is `true` only for `VERSION_CONFLICT` and `STORAGE_UNAVAILABLE`, except that `STORAGE_UNAVAILABLE` is `false` when no workspace is found, and when a bucket refuses the credentials (401 or 403): waiting never fixes either.

### Exit codes

| Code | Meaning |
|---|---|
| 0 | Success, including `existing` and `unchanged` |
| 1 | Internal failure |
| 2 | Usage or validation error |
| 3 | Not found |
| 4 | Conflict: version, or an incompatible deduplication |
| 5 | Storage unavailable or I/O error |
| 6 | `check` found issues: its findings are data on stdout, not an error |

### Error and warning codes

| Code | Kind | When |
|---|---|---|
| `INTERNAL` | error, 1 | An unexpected failure inside Kravis itself |
| `MISSING_ACTOR` | error, 2 | A write without an actor |
| `ACTOR_NOT_LIVE` | error, 2 | The actor does not exist or is not live |
| `UNKNOWN_FIELD` | error, 2 | Agent input with a field the schema does not define |
| `INVALID_VALUE` | error, 2 | A value outside its catalog or format, or an unknown command; `details.allowed` lists the valid values |
| `HOLDER_MISMATCH` | error, 2; check finding | A link to a record of another holder. As an error, `details.field` names the link; as a check finding, it is a link already on disk to a record of another holder |
| `NOT_FOUND` | error, 3 | The ID or alias does not exist |
| `VERSION_CONFLICT` | error, 4 | The record kept changing during 3 attempts |
| `DEDUP_CONFLICT` | error, 4 | The natural key exists with contradicting data, or identifying references are split across two interactions |
| `REFERENCED` | error, 4 | A delete of a record that others refer to (for an interaction that a task comes from, the hint names the steps: delete the tasks in `details.referrers`, then the interaction, then create the interaction and those tasks again), or closing a project that still has live tasks; `details.referrers` lists the records (the live tasks, for a close) |
| `WORKSPACE_EXISTS` | error, 2 | `init` with data that does not match the existing workspace, or that conflicts with the files an interrupted `init` left (another organization, user or timezone) |
| `STORAGE_UNAVAILABLE` | error, 5 | The workspace cannot be read or written |
| `WORKSPACE_FILE_MISSING` | check finding | `kravis.json` or `config.json` does not exist |
| `WORKSPACE_FILE_INVALID` | check finding | `kravis.json` or `config.json` exists but cannot be read as the file it should be |
| `ORPHAN_SIDECAR` | check finding | A `.md` sidecar has no `.json` record next to it |
| `UNREADABLE_RECORD` | check finding | A record file, or an event file of the change log, exists but cannot be read |
| `MALFORMED_RECORD` | check finding | A record file is not valid JSON for a record, or has no `id`; or an event file of the change log is not a valid event |
| `INVALID_RECORD` | check finding | A record breaks its type's rules: an ID of the wrong form or that does not match its file name, a field of the wrong type, no `live` flag, a `version` below 1, no `created_at` or no `created_by` (an update of such a record is refused with `INVALID_VALUE` and a hint to repair it by hand; Kravis never invents them), a person with neither name nor email, a holder left without a live human by two retirements that raced (one whose users include no live human, or any holder when the workspace has no live human left), an invalid or repeated email or domain, or a provider domain on an organization. Also: a deal whose category or `live` disagrees with its stage, with a lost reason outside the lost category or none inside it, or whose holder is one of its parties; a task with both a project and a deal; a live task in a project that is not live; a note without subjects or without its text sidecar |
| `EVENT_MISSING` | check finding | A record's change log has a gap: from its first event, its events do not lead one version after another to its current version (0 once deleted), or a record created since the change log began (at or after its oldest event) has no create event. A record created before the change log began, with no events or a first event above version 0, is no gap. A gap that a write made while `check` reads explains is read again and not reported |
| `KEY_WITHOUT_VALUE` | check finding | A deduplication key points to a record that does not exist or no longer has the value |
| `VALUE_WITHOUT_KEY` | check finding | A record has an email or domain whose deduplication key is missing or points to another record |
| `BROKEN_REFERENCE` | check finding | A user, an affiliation or a deal refers to a record that does not exist: a holder, a handler, a linked person or an organization; a deal's party |
| `DANGLING_REFERENCE` | check finding | A work record refers to a record that does not exist: an interaction's holder, participant, initiator, deal or project; a task's project, deal or related record; a project's deal or related record; a note's subject |
| `VALUE_NOT_IN_CATALOG` | check finding | A catalog-valued field holds a value that the catalog for its holder no longer has, such as an interaction's channel, a deal's stage, party role, holder role or lost reason, or a task's status; the next update of the record must replace it. A task's purpose is the exception: it never changes, so a purpose in use is grandfathered. Removing it from the catalog only stops new tasks from taking it; the tasks that have it keep it, `update` does not require replacing it, and `check` does not report it |
| `SIMILAR_EXISTS` | warning | A slug got a `-2` suffix; `details.id` names the existing record |
| `GENERIC_ADDRESS` | warning | A person was created from `info@`, `noreply@` or a similar address |
| `MULTIPLE_AFFILIATIONS` | warning | A participant person has several affiliations, so none was added |
| `UNKNOWN_SOURCE` | warning | A source reference to a source that is not in the catalog |
| `GLOBAL_BUCKET` | warning | A write went to a workspace in a Global bucket, where conditional writes hold only within one region; with writers in several regions, use a Single-region or Multi-region bucket (`docs/storage.md`, Consistency) |
| `EVENT_NOT_WRITTEN` | warning | A record was written but its event in the change log was not; the write stands, and `kravis check` reports the gap. `details.id` names the record and `details.event` the event file |
| `NOT_LIVE_HIDDEN` | warning | A `search` without `--all` left out hits that are not live; `details.count` says how many |
| `NO_RECORD_HAS_ALL_WORDS` | warning | A `search` of several words found nothing; `details` says how many records each word matches alone, such as `{"carter": 1, "acme": 1}` |

A check finding is data on `kravis check`, with exit code 6, not an error.

`INVALID_RECORD` also reports a person's phone whose number or extension is invalid, whose type is not a vCard type or appears twice, or whose number and extension the person has twice.

### Input

- Agent input is strict: unknown flags and fields are refused (`UNKNOWN_FIELD`). Records read from disk are tolerant instead: Kravis keeps their unknown fields.
- Long text is passed with `--summary-file`, `--description-file` or `--text-file`, or as `-` to read it from stdin. Text from stdin drops one trailing newline (the one a pipe adds); text from a file is kept as is.
- Repeatable flags (`--email`, `--domain`, `--participant`, `--ref`, `--role`, `--related`, `--subject`, `--deal`, `--project` on interactions) add values, on `create` and on `update`; each has a `--remove-<flag>` counterpart on `update`, except `--role`, which changes through `deal party`. No flag replaces a whole list.
- `--phone` on `person create` and `person update` is repeatable and takes `[type[,type…]:]number[;ext=N]`, such as `--phone "work,cell:+1 202 555 0143"` or `--phone "+1 202 555 0100;ext=12"`. The number is an optional `+` and 3 to 20 digits with spaces, `-`, `.`, `(`, `)` or `/` between them, at most three of `-`, `.`, `(`, `)` and `/` between two digits; it is stored as typed, trimmed and with inner whitespace collapsed. The extension, after `;ext=` as in a tel URI (RFC 3966), is 1 to 10 digits. The types are optional and are the vCard 4.0 ones (RFC 6350): `work`, `home`, `text`, `voice`, `fax`, `cell`, `video`, `pager`, `textphone`. Anything else is `INVALID_VALUE` with `details.field: "phone"`. Phones keep the order given, the first being the main one. On `update`, `--phone` adds a phone at the end; a phone the person already has, the same number and extension, keeps its place and takes the types given, and is `unchanged` when they are the same, in any order. `--remove-phone number[;ext=N]` removes the phone with that number and extension, compared after the same normalization; a prefix of known types, as in the `--phone` form, is ignored, and the rest is not validated, so a value written by hand can still be removed. A phone given without types on a phone the person has leaves it with no types. A `--remove-phone` that matches no phone, such as one without the extension of the stored phone, changes nothing and is `unchanged`; an empty `;ext=` on a removal means no extension. An update that adds and removes the same phone adds it, then removes it. To make another phone the main one, remove the phones before it and add them back with their types. A phone never deduplicates or works in place of a person ID: two people may share one, a phone given to a person command (`person get`, `update`, `delete`, `affiliation`) is `NOT_FOUND` with a hint to `kravis search` it, and one given as a participant, party, related record or subject is `INVALID_VALUE`, like any value that is not a reference. A `person create` that finds a person by email and carries a phone that person lacks, or has with other types, is `DEDUP_CONFLICT` with `details.field: "phone"`, every clashing phone in `details.values` and a hint to see the person's phones with `person get --fields phones` and add them with `person update`; the error does not list the person's phones. An update of a person with a phone written by hand that breaks the rules is `INVALID_VALUE` with `details.field: "phones"`, the phone in `details.value` and a hint to remove it with `--remove-phone`, which works on such a phone; the hint shows the command only when the value holds no character a shell reads, and otherwise says to pass `details.value` as the argument. A number written by hand that holds `;ext=` itself is removed by that text, not as the phone with that extension.
- `deal create` takes one `--party`, the deal's first party; repeating it is `INVALID_VALUE` with `details.field: "party"` and a hint to add the others with `deal party add`. `--role` repeats for that party. The other parties come with `deal party add` (see the [reference](https://diegomarino.github.io/kravis/reference/deals/)): `kravis deal create --party pe_ben-carter --holder-role advisor`, then `kravis deal party add dl_ben-carter pe_mira-vale --role client`.
- A deal's managers are live humans of its holder, in order, the main one first: `deal create` takes `--manager`, repeatable, and `deal update --managers <a,b>` replaces them all, while `--managers ""` clears them. A manager that is an agent or works for another holder is refused, as an assignee would be. A manager of a live deal stays live: `user update --live=false` is `REFERENCED` until the deal's managers are replaced, and a deal with a manager who is no longer live returns to an ongoing stage only after they are.
- `task create` without `--assignee` takes the first manager of the task's deal: its own, its project's or the one its interaction gives. Without a deal or without managers, `--assignee` is still required. Changing a deal's managers leaves its existing tasks with their assignees.
- An empty value clears an optional field: `--agent ""`, `--due ""`.

### Compact views

Every compact view has `id`, the name or title, `live`, and `holder` on work records. Each type adds:

| Type | Fields |
|---|---|
| User | `kind`, `holder`, `person` (when linked) |
| Organization | `domains`, `own` |
| Person | `emails` |
| Interaction | `occurred_at`, `channel`, `direction`, `subject`, `excerpt` (when it has a summary), `participants` |
| Task | `status`, `category`, `assignee`, `agent`, `due`, `project`, `deal` |
| Deal | `name`, `stage`, `category`, `holder_role`, `managers`, `lost_reason` |
| Project | `deal` |
| Note | `subjects`, `excerpt`, `created_at` |

A note has no title, so its view has no name: `excerpt` is the first line of its text, cut at 80 characters. An interaction's `excerpt` is the first line of its summary, cut the same way, so a list shows what happened without `--fields summary`. A deal's name is optional and omitted when empty. `--full` adds what the compact view leaves out (`--fields` picks some of it), and plain `get` stays compact: a deal's `pipeline`, `parties` and description; a project's `related` and description; a task's `related` and description; an interaction's `deals` and `projects`; a note's full `text`.

A person's `phones` is not in the compact view: `--fields phones`, `--full` and the reply of a write that changed them show it.

## Discovery

`kravis schema [type]` returns a JSON Schema generated from the Go types. For each record type it gives:

- the catalog values that apply to the actor's holder, as enumerations;
- the category of every status and stage;
- the value used when a field is omitted;
- the default list order;
- the error codes that can occur.

It is the single source for agents, the skill, the future MCP server and the tests. The skill teaches agents to query it rather than copy it. `--help` is for people.

## Naming for agents

Agents arrive with other products' vocabulary. The CLI guides them back to Kravis's terms (see `GLOSSARY.md`):

- An unknown flag that is a common synonym gets a `hint` pointing to the Kravis flag: `--owner` points to `--assignee`, and `--delegate` points to `--agent`. Linear calls the agent working for a human its `delegate`, and most CRMs call the assignee `owner`.
- `role` appears only inside a party (`parties[].roles`, `--role` on `deal party add`), never on its own. Future permissions will be called `permission` or `grant`.
- There is never a bare `source` field. In Salesforce and HubSpot it reads as the marketing lead source, so it always appears inside a source reference (`references[].source`).
- The holder works like Odoo's multi-company `company_id`: people and organizations are shared, and records of different holders cannot be linked. Help texts say so, because agents trained on Salesforce or Dynamics may read "organization" as the tenant.

## Command reference

Every command, with its flags, the values they accept and examples of its output, is in the [CLI reference](https://diegomarino.github.io/kravis/reference/), generated from the command tree. `kravis <command> --help` prints the same text.

## Commands

| Command | Notes |
|---|---|
| `kravis init --timezone <zone> --organization <name> --user <key> [--user-name <name>] [--user-email <email>]` | Creates `kravis.json`, `config.json` with the default catalogs, the first own organization and the first human, who is `created_by` of everything it creates and becomes the default actor in the local configuration. With `--user-email`, the first user is linked to the person with that email: if no person has it, `init` creates one, named `--user-name` or, without it, only with the email; if one exists, it is linked unchanged, even with another name. It validates everything before writing. On an initialized workspace it returns `existing` when the data matches, and otherwise fails with `WORKSPACE_EXISTS`, a hint, and `details.field`, `details.value` (what `init` was given) and `details.workspace` (what the workspace has) for the field that conflicts, `user-email` among them (another `--user-email` is data that does not match, like any other). `kravis.json` is written last, so rerunning an interrupted `init` with the same data completes it; with data that conflicts with the files it left (another organization, user or timezone) it fails with `WORKSPACE_EXISTS` |
| `kravis workspace [--set-actor <user>]` | The workspace in use (ID, connector, location, source) and the resolved actor with its source and holder, or `null` without one. `--set-actor` stores the default actor and needs no actor |
| `kravis schema [type]` | See Discovery |
| `kravis search <text> [--type <type>]… [--all] [--fields <a,b>] [--full] [--limit <n>] [--cursor <c>]` | Finds records by their own text, without knowing their type or ID. See [Search](#search) |
| `kravis changes --since <instant> [--by <user>]… [--type <type>]… [--all-holders] [--limit <n>] [--cursor <c>]` | Lists the records of every type updated since an instant. See [Changes](#changes) |
| `kravis daily [--user <human> \| --team] [--since <instant>] [--deals-limit <n>] [--tag <tag>]… [--any-tag <tag>]…` | The day of one human or of the holder: tasks, deals and changes. See [Daily](#daily) |
| `kravis log [--since <instant>] [--until <instant>] [--by <user>]… [--type <type>]… [--id <id>]… [--holder <holder>] [--limit <n>] [--cursor <c>]` | Lists the change log, oldest first. See [Log](#log) |
| `kravis log repair <id>` | Closes the gaps of one record's change log that `check` reports as `EVENT_MISSING`, also once the record is gone. See [Log](#log) |
| `kravis check` | Prints its findings (`code`, record, `message`) on stdout as `data` and exits 6 if there are any. They are data, not a failure of the command. It never writes |

Behavior to note:

- Adding a person with exactly one affiliation as a participant also adds that organization. With several affiliations nothing is added, and the response carries `MULTIPLE_AFFILIATIONS`.
- A task created with `--interaction` has a purpose (`follow-up` by default) and deduplicates by (interaction, purpose).
- Repeating an update or a transition with the same values returns `unchanged`.




### Parents, related records and refusals

- A task has at most one parent. `--project` together with `--deal` is `INVALID_VALUE`. A task in a project stores only the project and takes the deal from it; a task stores a deal only when the deal is its direct parent. The parent is fixed at creation: to fix a wrong one, delete the task and create it again.
- A task created with `--interaction` and no parent takes the interaction's project or deal when it has exactly one between both; with several it fails with `INVALID_VALUE`, `details.field: "project"` and the candidates in `details.allowed`; with none it has no parent. An explicit parent wins.
- `--related` takes people, organizations, deals and projects; a deal or project of another holder is `HOLDER_MISMATCH` and any other type `INVALID_VALUE`.
- `--related-to <id>` on `task list` matches a task related to the record, or whose parent is that deal or project, or, for a deal, whose project is tied to it, or whose source interaction (`from`) has the record as a participant. `--deal` on `task list` matches the same way: tasks of the deal and tasks of its projects. `--deal` on `interaction list` likewise matches interactions linked to the deal and those linked only to a project tied to it. On `note list` it matches a subject. Other lists have only their specific filters.
- `--stale <days>` on `project list` and `deal list` keeps only the live records, even with `--all`, whose last activity is before now minus that many days, and lists them oldest activity first. The last activity is the latest `updated_at` of the record and of every record that refers to it, the same referrers that make `delete` `REFERENCED`; a read limited to a holder counts only that holder's referrers, since it cannot see the others, and `--all-holders` counts every one. Each record of that list shows its `last_activity`; without `--stale` the field is not shown. It combines with AND with the other filters and is echoed as `stale` in `filters`. `--stale` below 1 is `INVALID_VALUE`.
- `delete` is `REFERENCED`, with the referrers, while any record refers to the target. A deal is referred to by its projects, tasks, interactions, notes and the related lists of tasks and projects; a project, by its tasks, interactions, notes and related lists; a person or an organization, also by deals (as a party), notes (as a subject) and related lists. A note is referred to by nothing.
- The skill lists the outreach recipe (the interaction filters above) and the briefing recipe (a person's or organization's interactions, notes with `--related-to`, deals with `--party`, and what is due today); their text is in the skill, not here.

### Tags

- Tasks, projects, deals, interactions and notes have `tags`: free labels such as `recurring`, `one-off` or a topic. People, organizations and users have none, since every holder shares them.
- A tag is lowercase letters and digits, words joined by hyphens. Kravis does not rewrite a tag: one in any other form, such as `Recurring`, ` one-off ` or `one_off`, is `INVALID_VALUE`, with the canonical form in the hint when there is an obvious one (`use recurring`). A record keeps its tags sorted without repeats.
- `create` takes `--tag` (repeatable). A create that finds an existing record (a task by interaction and purpose, an interaction by reference) is `DEDUP_CONFLICT` when that record lacks a tag it was given. `update` takes `--add-tag` and `--remove-tag` (repeatable), applied to the version just read on every attempt, so two agents adding different tags at once keep both; or `--tags <a,b>` to replace the list, where `--tags ""` clears it. `--tags` with `--add-tag` or `--remove-tag` is `INVALID_VALUE`.
- `list` takes `--tag` (repeatable: records with every one) and `--any-tag` (repeatable: records with at least one). They combine with the other filters and appear in `filters` as `tag` and `any_tag`.
- `catalogs.tags` in `config.json` is optional. Absent or null, any tag is allowed. When present, a tag outside it is `INVALID_VALUE` on `create`, on `update` (`--add-tag`, `--tags`) and in a list filter; `--remove-tag` takes any value as given, so it still removes a tag the catalog dropped or a malformed one written by hand, and `check` reports a dropped tag as `VALUE_NOT_IN_CATALOG`. A repeated `task create` that finds its task returns it as `existing` even when the catalog has since dropped one of its tags, as with the other catalogs. `kravis schema` lists the catalog as the enumeration of `tags`.
- A create inherits tags. With `inherited_tag_prefixes` in `config.json`, such as `["ent-"]`, a new record also gets the tags of its direct parents that start with one of those prefixes; without it, nothing is inherited.
  - A project inherits from its deal; a task from its project or deal, given or taken from its interaction, or from the interaction itself when it has no parent; an interaction from its deals and projects; a note from the deals and projects among its subjects. Several parents give the union. Deals inherit nothing, and `related` is not a parent.
  - `--tag` adds to the inherited tags. To drop an inherited one, remove it afterwards with `update --remove-tag`.
  - Only a create inherits: no update copies or removes tags when a link or a parent's tags change, and the next task of a series copies the previous one's tags.
  - A parent's tag that is malformed or outside `catalogs.tags` is left out, without an error.
  - A repeated create compares only the tags given with `--tag`: the record it finds stays as it is.

### Recurring tasks

- `--recurrence '<rrule>'` on `task create` or `task update` makes a task repeat. The value is an RRULE of RFC 5545, such as `FREQ=MONTHLY;BYMONTHDAY=-1` or `FREQ=WEEKLY;BYDAY=MO,TH`, with or without the `RRULE:` prefix and without `DTSTART`: the series starts at the first task's due date. Any valid rule is accepted, `BYDAY` included, and it means what RFC 5545 says: `BYMONTHDAY=31` skips the months that have no 31st, and the last day of a month is `BYMONTHDAY=-1`. An invalid rule, a `DTSTART`, `BYEASTER` (not in the RFC), an `INTERVAL` or `COUNT` below 1, or `COUNT` together with `UNTIL` is `INVALID_VALUE`, with a hint that shows an example.
- A recurring task needs a due date: without one it is `INVALID_VALUE` with `details.field: "due"`, and `update --due ""` is refused while the task has a recurrence.
- The task stores `recurrence` as given, without the prefix. It also stores `series`, the ID of the first task of the series, and `series_start`, that task's due date, on every task of the series, so the series keeps its start when the first task is deleted.
- Moving a live recurring task to a status of the `done` or `canceled` category first creates the next task of the series, in `todo`, with the same title, assignee, agent, parent, tags, recurrence, series and series start. Its due date is the rule's first occurrence on a day after the closed task's due date, counted from `series_start` in the workspace timezone, so a late close never shifts the series. `COUNT` and `UNTIL` are evaluated by the rule from `series_start`; when the rule has no more occurrences, no task is created. Only then is the close written. A series has one task per due date: a close that is repeated, or two at once, find the same next task, and an `update --due` onto a date the series already has is `INVALID_VALUE`.
- If the next task cannot be created (its assignee or agent is no longer live, or its project is closed), the close fails with that error and the task stays live. `project close --cancel-tasks` cancels a recurring task without a next one: the series ends with the project.
- `task update <task> --recurrence ""` ends the series with that task: it keeps `series`, and closing it creates nothing. A new rule on update replaces the old one and keeps the series' start; on a task without a series it starts one at the task's due date.
- `task list --series <task>` lists the tasks of a series. `next_due`, in the view with `--full` or `--fields next_due`, is the due date of the task that follows a recurring one, and is absent when the rule has no more occurrences.

## Search

`kravis search <text>` is the one global text search. Lists have no `--match`; type-specific filters stay on each `list`.

- **Match.** The text is split on whitespace into words. A record matches when every word appears in at least one of its searched fields, in any order, each word as a substring anywhere (no wildcards). Case and accents are ignored: text and fields are folded as slugs are (lowercase, accents removed), and other characters are kept as they are.
- **Searched fields**, only the record's own text: a person's name and emails; an organization's name and domains; an interaction's subject and summary; a task's title and description; a deal's and a project's name and description; a note's text. IDs and links are not searched. To get what is linked to a hit, `search`, then the filters of each list (`--related-to`, `--participant`, `--party`, `--deal`, `--project`, as that list has them).
- A person's phone numbers are searched too, as stored, under the field `phones`; their extensions and types are not. A word matches a number as a substring like any other field, so `555-0143` finds `+1 202-555-0143` but not `+1 202 555 0143`.
- **Scope.** The records of the actor's holder plus the shared directory (people and organizations), stated in `filters.holder`; `--all-holders` removes the limit, and a search without an actor is not limited, with no `filters.holder`, exactly as in a `list`. Users are not searched.
- **Flags.**
  - `--type <type>` is repeatable and narrows the search to those types: `person`, `organization`, `interaction`, `task`, `deal`, `project`, `note`. An unknown type, `user` included, is `INVALID_VALUE` with `details.field: "type"` and the searchable types in `details.allowed`.
  - `--all` includes records that are not live. By default only live records are searched and `filters.live` is `true`; with `--all` it is not listed. Notes are always live.
  - `--limit` and `--cursor` work as in lists.
  - `--fields a,b` and `--full` widen each hit's compact view as in lists: a field widens the hits of the types that define it, and a name that none of the searched types defines is `UNKNOWN_FIELD`.
- **Response.** The list shape: `data`, `filters`, `total` and `next_cursor`. Without `--all`, hits that match but are not live are left out and a `NOT_LIVE_HIDDEN` warning says how many. A search of several words that finds nothing, not even a record that is not live, has a `NO_RECORD_HAS_ALL_WORDS` warning with how many records each word matches alone, folded as the search folds it, under the same types and `--all`. `filters` holds `holder`, `live`, `type` when given and `text`. Each hit in `data` has:
  - `type`;
  - the compact view of its type;
  - `updated_at`;
  - `matches`: one `{"field": "<field>", "excerpt": "<text>"}` for each field that matched. A short field (name, email, domain, title, subject) gives its whole value; when the field holds several values (emails, domains), the first one, in stored order, that contains a word of the text. A long text (summary, description, note text) gives a window of 80 characters around the first match, with `…` where the text is cut.
- **Order.** By `updated_at`, newest first, with the ID breaking ties. A record without `updated_at` uses its `created_at`, both for the hit's `updated_at` and for the order.
- **Errors.** Text with no words (empty or only spaces) is `INVALID_VALUE` with `details.field: "text"` and a hint to give at least one word. A bad `--limit` or `--cursor` is `INVALID_VALUE` as in lists. A search that finds nothing is `data: []`, not an error.

For example, `kravis search "ruiz acme"` has `"filters": {"holder": "org_acme-example", "live": true, "text": "ruiz acme"}` and a hit such as `{"type": "person", "id": "pe_elena-ruiz", "name": "Elena Ruiz", "emails": ["e.ruiz@example.com"], "live": true, "updated_at": "2026-11-20T10:00:00Z", "matches": [{"field": "name", "excerpt": "Elena Ruiz"}, {"field": "emails", "excerpt": "e.ruiz@example.com"}]}`.

## Changes

`kravis changes --since <instant>` lists what changed in the workspace since an instant, for routines that summarize what each person and agent did.

- **What it returns.** One row per record of any type (`user`, `person`, `organization`, `interaction`, `task`, `deal`, `project`, `note`), live or not, whose `updated_at` is at or after the instant, as the record is now. It is not a history of events: a record changed three times is one row, and `updated_by` is only its last author.
- **Rows.** Each has `type`, `id`, `version`, `updated_at`, `updated_by` and `title`: a task's title, an interaction's subject, the name of the other types, and a note's excerpt (empty when the record has none).
- **Flags.** `--since` is required and takes an instant as lists do; without it, or with any other value, the command is `INVALID_VALUE`. `--by <user>` keeps the records whose last author is one of the users, and `--type <type>` narrows to those types; both are repeatable. An unknown type is `INVALID_VALUE` with the types in `details.allowed`. `--limit` and `--cursor` work as in lists.
- **Scope.** The records of the actor's holder plus users, people and organizations, stated in `filters.holder`; `--all-holders` removes the limit, as in a `list`.
- **Response.** The list shape: `data`, `filters` (`holder`, `since` as an instant in UTC, `by` and `type` when given), `total` and `next_cursor`.
- **Order.** By `updated_at`, oldest first, with the ID breaking ties.

## Daily

`kravis daily` reports the day of one human, or of the whole holder with `--team`, in one response. It reads each type once and never writes.

- **Whose day.** The actor's, or the handler's when the actor is an agent. `--user <human>` gives another human of the actor's holder, without changing the actor. Without an actor, `--user` gives the holder too, `--team` has no holder limit, and neither is `MISSING_ACTOR`. `--user` with `--team`, an agent or a human of another holder is `INVALID_VALUE` with `details.field: "user"`; a user that does not exist is `NOT_FOUND`.
- **Tasks.** `overdue`, `today`, `this_week` and `undated` are arrays of live tasks (open or waiting) in their compact view: due before today, today, from tomorrow to this week's Sunday, and without a due date. Each task is in one section at most: those due after Sunday are in none. All are complete, in the order of `task list`. Dates are in the workspace timezone. A human's are the tasks they are the assignee of.
- **Deals.** `deals` has `data`, the live deals with their `last_activity` (as `--stale` defines it), least recent first, and `total`. A human's are those they manage. `--deals-limit <n>` (50 by default, 0 for all) limits only this section, and there is no cursor.
- **Changes.** `changes` holds every row `kravis changes` gives since `--since` (24h by default, any instant `kravis changes` takes). A human's are their tasks and the deals they manage, live or not, and the projects, tasks, interactions and notes of those deals, by any author. People, organizations and users appear only with `--team`. As in `kravis changes`, deletes do not show, nor which fields changed: `kravis log` has them.
- **Tags.** `--tag` and `--any-tag` work as in lists, on every section and on each record's own tags, whatever those of its deal or project. With them the changes leave out people, organizations and users, which have no tags.
- **Response.** `data` with the six sections and `filters` (`holder`, `user`, `today`, `week_end`, `since`, `deals_limit`, and `tag` and `any_tag` when given). It has no `total` or `next_cursor` of its own. On a terminal, one table per section.

## Log

`kravis log` lists the change log: one immutable event per successful write (create, update or delete; a status change is an update). How events are stored is in `docs/storage.md`, The change log.

- **Event.** `at` (RFC 3339, UTC, to the second), `actor`, `op` (`create`, `update` or `delete`), `type`, `id`, `holder` (absent for people and organizations), `version_before`, `version_after` (0 after a delete) and `fields`, the names of the fields that changed, never their values; a changed long text is `text`. A create lists the fields it set; a delete lists none. A write that changes nothing leaves no event.
- **Flags.**
  - `--since` and `--until` bound `at`: at or after `--since`, before `--until`. Each takes an RFC 3339 time (without its offset, in the workspace timezone), a date (its midnight in the workspace timezone) or a duration back from now in hours or days (`12h`, `7d`). With `--since`, only the folders of the range are listed, from its day to `--until` or, without it, to the day after today (for a writer whose clock runs ahead): one per day for up to 31 days, one per month for up to a year, and every event beyond that or without `--since`. `--verbose` logs each prefix listed. Only the files whose name falls in the range are read.
  - `--by <user>`, `--type <type>` and `--id <id>` are repeatable; the values of one flag combine with OR, the flags with AND. An unknown type is `INVALID_VALUE` with the types in `details.allowed`.
  - `--holder <holder>` keeps the events of that holder's records.
  - `--limit` and `--cursor` work as in lists.
- **Scope.** An actor sees the events of its own holder's records and of the people, organizations and users every holder shares, as in a `list`, stated in `filters.holder`; `--all-holders` removes the limit.
- **Response.** The list shape: `data`, `filters` (`holder`, `since` and `until` as instants, `by`, `type`, `id`), `total` and `next_cursor`. Events are sorted by `at`, then by their file name.
- **Gaps.** An event that cannot be written leaves the record written, with the `EVENT_NOT_WRITTEN` warning; `kravis check` reports the gap as `EVENT_MISSING`. When the command fails after a write that stood, its error carries no warnings: `--verbose` logs the missing event. An event file that cannot be read or decoded fails `log` with `STORAGE_UNAVAILABLE`, `details.event` naming it; `check` reports it.
- **Repair.** `kravis log repair <id>` writes, by the actor, one event with `op` `repair` and no `fields` per gap of the record's chain: from the version the log leaves to the one it lacks, the last to the record's current version, or 0 once the record is gone (deleted with Kravis or removed by hand). It returns them in `data`, an array, empty when the chain has no gap, so running it again writes nothing. A repair says that writes went unlogged, never what they changed. Run it when nobody else writes to the workspace: it reads the record before and after the log, and a record that changed in between fails with `VERSION_CONFLICT`, writing nothing; a write whose event is still on its way, or another repair at the same time, can still leave a duplicate step, which `check` reports. An ID with neither a record nor events is `NOT_FOUND`, and so is a work record of another holder, as for every write; a record that cannot be read is `INVALID_VALUE`, and `check` reports it. The procedure is in `docs/storage.md`, Recovery.

## Ready for later

- `--request-id`.
- `export` in NDJSON.
- A composite command for an interaction plus its follow-up.
- MCP.
- `--group-by`.
- A retention period for the change log and a command that prunes it.
- `check --fix`.
- A count of results in other holders when a read is limited to the actor's holder. In the MVP the response only states the filter, in `filters.holder`.
