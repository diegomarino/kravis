---
name: kravis
description: Use Kravis, a CRM for agents, to record interactions with people and organizations, follow them up with tasks, and keep the history in one workspace of JSON files. Use it when asked to log an email, meeting or call, to remember who was involved, to create or move a follow-up, to run a deal or a project, to write a note, to see what is overdue or due today, to prepare a briefing on a person or organization, or to count a person's outreach.
---

# Kravis

Kravis is a command, `kravis`, over a workspace: a folder with one JSON file per record. Force JSON with `--output json` (or `KRAVIS_OUTPUT=json`) on every call: on a TTY, including a PTY-backed terminal, the default is a table. Then a success is one JSON object on stdout, and an error is one on stderr with a `code` and `details`, and usually a `hint`: it may be absent. `--help` is always text. Read the `hint` and `details.allowed` before you retry. `kravis task create --help`, and the same for any command, gives its flags and `kravis schema <type>` the fields.

## Find the workspace and the actor

- The workspace is `--workspace <folder | s3://…>`, then `KRAVIS_WORKSPACE`, or the nearest folder with `kravis.json` above the current one. `kravis workspace` shows which one you are on: `connector` (`local` or `s3`), `location`, `source` (`flag`, `environment` or `search`), and your actor. Run it before the first write when you are not sure. Outside any workspace every command fails with `STORAGE_UNAVAILABLE`. In a new folder run `kravis init --timezone <zone> --organization <name> --user <key> --user-name <name> --user-email <email>`: with `--user-email` the first user is linked to the person with that email, created if none has it.
- A workspace shared between machines lives in a bucket: `KRAVIS_WORKSPACE=s3://<bucket>/<prefix>`, with the endpoint (`AWS_ENDPOINT_URL_S3` or `KRAVIS_S3_ENDPOINT`; for Tigris, `https://t3.storage.dev`) and the AWS credentials in the environment. Never print or store the credentials. A folder that is a mount of the bucket (tigrisfs) only serves to read: a write there fails, and its hint names the `s3://` URL to use instead. On `STORAGE_UNAVAILABLE` read `retryable`: when it is `false` with a hint about credentials, retrying never helps, so tell the person. On a `GLOBAL_BUCKET` warning, the write went through: tell the person once that the bucket should be Single-region or Multi-region.
- Write as yourself: an agent's actor is its own user, never its handler. A write needs an actor, a live user: `--actor <user>`, then `KRAVIS_ACTOR`, then the default stored on this machine. `kravis workspace` shows who you are and for which holder under `actor`, which is `null` when there is none. `kravis workspace --set-actor <user>` stores the default.
- `init` creates the first human. Add another human with `kravis user create <key> --human --holder <organization>` and an agent with `kravis user create <key> --agent --holder <organization> --handler <human>`: an agent needs a live human of the same holder as its handler. The ID is `us_<key>`. To link a human to a person: `kravis user update <user> --person <person>`.
- A work record (deal, project, task, interaction, note) belongs to the holder of the actor. A write is always limited to your holder's. A read is limited to it only when an actor is declared (`--actor`, `KRAVIS_ACTOR` or the stored default): with none, `list` returns every holder's records. Run `kravis workspace` before any holder-specific read (when `actor` is `null`, nothing will be limited), then check `filters.holder` in the read's own response: when it is absent, nothing was limited. To read one holder's records, pass its user: `kravis task list --actor <user>`. `--all-holders` lifts the limit. People, organizations and users are shared.

## Ask Kravis, do not copy it

Query `kravis schema <type>` for a type's fields, the catalogs that apply to you (channels, purposes, task statuses with their category), the value used when a field is omitted, the default order, the compact view and the error codes. The types are `user`, `organization`, `person`, `interaction`, `task`, `deal`, `project` and `note`. Each property says which flag sets it. `kravis schema` alone prints every type. Never copy its values into your notes: they change with the workspace.

`kravis <type> list|get|create|update|delete` is the same for every type. Add `--fields <a,b>` or `--full` to widen what a command prints. A create that has a natural key returns `existing` when repeated: a person by email, an organization by domain, an interaction by an identifying reference such as the Message-ID, a task by its interaction and purpose. A task without `--interaction`, or an interaction without a reference, has none: after a lost answer, list before you create it again.

## Record an interaction and its follow-up

Three calls, each safe to repeat when the interaction carries its Message-ID.

1. Find or create the people: `kravis person create --name <name> --email <email>`. An email that exists returns that person. An organization without a domain has no natural key: on `SIMILAR_EXISTS` (its `details.id` names the existing one), check whether it is the same organization and use the existing one instead of keeping the `-2`. To say a person works at an organization, use `kravis person affiliation add <person> <organization> --title <text>`; never add the organization as a participant for that. A person with a single affiliation brings that organization into the participants by itself. To keep a phone, create the person with name and email only, then `kravis person update <person> --phone <phone>`: a create that carries a phone the person lacks, written another way or with other types, is `DEDUP_CONFLICT`, while update adds it. Check the phones first with `kravis person get <person> --fields phones`. The form is `[type[,type…]:]number[;ext=N]`, the types are vCard ones (`work`, `home`, `cell`, `voice`, `fax`, `text`, `video`, `pager`, `textphone`) and optional, and the first phone is the main one. `--remove-phone <number[;ext=N]>` removes one; give the extension too. A phone given again without types loses its types. A phone never finds or deduplicates a person: never use one in place of an ID or email.
2. Record the interaction: `kravis interaction create --channel <channel> --occurred-at <time> --subject <subject> --participant <person> --ref <reference>`. Add `--summary-file -` and pipe the summary in. `--direction inbound --initiated-by <participant>` says the other side started it; never guess the initiator. An outbound one, which is the default, is `--direction outbound --initiated-by <user>`, the user who started it.
3. Create the follow-up from it: `kravis task create --title <title> --assignee <user> --interaction <interaction> --due <date>`. It has the purpose `follow-up` and there is one per interaction and purpose, so creating it again returns the same task. An agent that creates it sets `--agent <itself>`, so the task says who carries it out.

### References

A `--ref <source>:<kind>:<id>[@<scope>]` ties the interaction to the item it came from, and an identifying reference recorded twice finds the same interaction. Record the Message-ID first: `email:message:<message-id>`, with no angle brackets. Add the provider's own IDs next to it: they do not identify, so a create with only those makes a second interaction when it is repeated after a lost answer: list before you create it again. How to get the Message-ID from Gmail, Outlook, IMAP and Apple Mail is in [references/message-id.md](references/message-id.md).

## Manage tasks

- `kravis task list` shows your holder's live tasks by due date. Narrow with `--assignee <user>`, `--category <category>`, `--overdue` or `--due-before <date>`, and add `--all` for the finished ones.
- `kravis task status <task> <status>` is the only way to change the status. `update` refuses it.
- `kravis task update <task> --due <date>` changes the rest. An empty value clears a field: `--agent ""`.
- A task has one assignee, a live human, and may have an agent that the assignee handles: `--agent <agent>`.
- A task of a deal, or of a project or interaction tied to one, may leave out `--assignee` when the deal has managers: it goes to the first one. `kravis deal get <deal> --fields managers` shows them.
- A task that repeats (a monthly closing, a weekly report) is one series, not tasks created by hand: `kravis task create --title <title> --assignee <user> --due <first date> --recurrence 'FREQ=MONTHLY;BYMONTHDAY=-1'`. The rule is an RRULE (RFC 5545) without DTSTART: the series starts at `--due`. `BYDAY=MO,TH` gives two weekdays, `BYMONTHDAY=-1` the last day of the month (`BYMONTHDAY=31` skips months without a 31st), and `COUNT` or `UNTIL` ends it. Moving a task of the series to a done or canceled status creates the next one, due from the rule and never from the day of the close: never create it yourself. `kravis task list --series <first task>` lists the series, `--full` shows `next_due`, and `kravis task update <task> --recurrence ""` ends the series with that task.

## Run a deal

- `kravis deal create --party <person or organization> --holder-role <party role> [--role <party role>] [--name <name>]` opens a deal at the first stage. A deal has no natural key: list with `kravis deal list --party <id>` before you create it again. Its ID comes from the first party (`dl_<party>`, then `-2`…); optional `--slug <slug>` makes it `dl_<slug>` instead, and fails with `DEDUP_CONFLICT` when that ID is taken, so a repeated create with the same `--slug` makes no second deal. `--manager <human>`, repeatable, names who leads the relationship, the main one first; `kravis deal update <deal> --managers <a,b>` replaces them.
- `kravis deal stage <deal> <stage>` is the only way to move it, and a lost stage needs `--reason <lost reason>`. `kravis deal party add <deal> <party> --role <party role>` adds a party.
- On a sell-side deal the client is the seller and the holder advises: `--party <client> --role client --role seller --holder-role advisor`, then each buyer with `kravis deal party add <deal> <buyer> --role buyer`. Check the roles in `details.allowed`.
- Add the client's contact person as a party too, `kravis deal party add <deal> <person> --role client`, so that the person's briefing finds the deal.
- Link work to it: `--deal <deal>` on `kravis interaction create` and `kravis task create`.

## Projects

- `kravis project create --name <name> [--deal <deal>]` and `kravis project list --deal <deal>`. A task takes `--project <project>` or `--deal <deal>` as its parent, never both, fixed at creation.
- `kravis project list --stale <days>` and `kravis deal list --stale <days>` list the live ones with no activity in that many days, oldest first, each with its `last_activity`: its own last change or that of any task, interaction, note or other record that refers to it.
- `kravis project close <project>` fails with `REFERENCED` while the project has live tasks. `--cancel-tasks` cancels them first; `kravis project reopen <project>` makes the project live again but leaves canceled tasks canceled: move them with `kravis task status`.
- `--related <id>` on a task or project adds a person, organization, deal or project that is not its parent.

## Notes

`kravis note create --subject <id> --text-file -` writes a note about people, organizations, deals or projects, with the text piped in. Repeat `--subject` for several. `kravis note update <note> --subject <id>` adds one, and `--remove-subject` removes one, never the last. A note that is no longer useful is deleted.

## Prepare a briefing

For "everything about Ben Carter": start with `kravis person get <email or id> --fields affiliations,phones`, which gives his name and emails, his affiliations, each with an organization and a title, and his phones, the main one first (when you do not know his ID, `kravis search "ben carter" --type person`). Then ask each list for his records with `--limit 0`, which returns them all (a list stops at 50 otherwise). For "how many", add `--count` to any list: it returns only `total` and `filters`, with `data` empty.

1. `kravis interaction list --participant <person> --fields summary --limit 0`: what happened, newest first, with each summary.
2. `kravis note list --related-to <person> --limit 0`: what is known about him.
3. `kravis task list --related-to <person> --limit 0`: the follow-ups about him, including those that came from an interaction with him.
4. `kravis deal list --party <person> --limit 0`: his deals. The tasks of those deals are not in step 3: for each deal, `kravis task list --related-to <deal> --limit 0`.

For an organization use the same commands with its ID. For a deal or project, `--related-to <deal>` on `task list` finds the tasks under it; `note list` matches only the notes that name it as a subject. For "this week": `--due-before` the day after the week's last day, in the workspace timezone. For "what is due today": `kravis task list --due-before <tomorrow> --assignee <user>` shows what is due today and what is overdue; add `--overdue` for the late ones alone. `--due-before` excludes its date, so for "the next N days" pass the day after the last one you want. Dates are in the workspace timezone.

## Find a record by its text

`kravis search <text>` finds a record without its type or ID: `kravis search "data room"` looks in names, emails, phone numbers, domains, subjects, summaries, titles, descriptions and note text, newest update first, and each hit says which fields matched, with an excerpt. Every word must appear in the same record: `"vogel norte"` finds nothing when the words are in a person and an organization, so search one name at a time; an empty result of several words warns `NO_RECORD_HAS_ALL_WORDS` with how many records each word matches alone. Narrow it with `--type <type>` (repeatable); `--all` adds records that are not live, and a warning says how many were left out. `--fields <a,b>` and `--full` widen each hit. It does not follow links: it never finds a record by its ID or by the people or deals it is linked to. For those, take the hit's ID to `--related-to`, `--participant`, `--party`, `--deal` or `--project` on the lists.

## Follow what changed

For a routine summary ("what changed since this morning", "what did each agent do today"): `kravis changes --since 12h --limit 0` lists every record updated since then, of any type and live or not, oldest update first, one row each with `type`, `id`, `version`, `updated_at`, `updated_by` and its title or name. Narrow it with `--by <user>` and `--type <type>`, both repeatable. It shows each record as it is now, not every edit: `updated_by` is only the last author, so a record two agents touched shows only the second.

Every list takes the same filters for its own type: `--updated-since`, `--updated-before` and `--created-since`, and `--updated-by` and `--created-by` (repeatable), for example `kravis task list --updated-since 2026-11-30 --updated-by <agent>`. An instant is an RFC 3339 time (`2026-11-30T08:30:00+01:00`; without the offset it is in the workspace timezone), a date (its midnight in the workspace timezone) or hours or days back from now (`12h`, `7d`). Save the time of a run and pass it as `--since` next time.

## Report the day

`kravis daily` gives in one response a human's live tasks (`overdue`, `today`, `this_week`, `undated`), the live deals they manage, least recent activity first, and `changes` in their work. It is the day of the actor, or of your handler when you are the actor.

- For another human of your holder, without changing the actor: `kravis daily --user <user>`.
- For the whole team: `kravis daily --team`.
- Changes cover the last 24 hours. On a Monday use `kravis daily --since 3d`, which reaches the same hour on Friday (`64h` does not). After a holiday pass the date of the last working day: `kravis daily --since 2026-11-27`.
- Deals stop at 50 and `deals.total` says how many there are: `--deals-limit 0` gives them all. The other sections are always complete.
- `kravis daily --team --tag <tag>` narrows every section to records with that tag of their own, whatever the tags of their deal or project: a record without the tag does not show.
- A change says that a record changed, not what: `kravis log --id <id> --since 24h` names the fields.

## Measure outreach

For "what outreach did Ana do in November": the outbound interactions she started, in the month.

`kravis interaction list --channel <channel> --direction outbound --initiated-by <user> --from 2026-11-01 --to 2026-11-30 --limit 0`

`total` counts interactions, not people: for "how many people", collect the person IDs in `participants` and count the distinct ones. `--to` includes its whole day. `--channel` narrows to one channel: drop it for all. Add `--participant <person>` for one person and `--with-agents` to count what her agents started too. Inbound ones are never outreach, and an interaction without an initiator matches no `--initiated-by`.

## Tags

Tasks, projects, deals, interactions and notes take tags for what is neither a status nor a holder, such as `recurring`, `one-off` or a topic: `kravis task create --title <text> --assignee <human> --tag recurring`. Change them with `kravis task update <task> --add-tag <tag>` and `--remove-tag <tag>`, which keep tags another agent added meanwhile; `--tags <a,b>` replaces them all and `--tags ""` clears them. Find them with `kravis task list --tag <tag>` (repeat it: every tag) or `--any-tag <tag>` (repeat it: at least one); the other lists take the same flags. A tag is lowercase words joined by hyphens, given exactly so: `Recurring` is refused, and the hint says `use recurring`. When `config.json` has `catalogs.tags`, only those tags are allowed. People, organizations and users have no tags.

When `config.json` has `inherited_tag_prefixes`, such as `["ent-"]`, a create also copies its parents' tags that start with one of them: a task from its project or deal (or, without one, from its interaction), a project from its deal, an interaction from its deals and projects, a note from the deals and projects it is about. Do not repeat those tags; `--tag` adds others, and `--remove-tag` on an update drops an inherited one. Only a create inherits: when you link a record to a deal or project later, add the tag in the same call, `kravis interaction update <interaction> --deal <deal> --add-tag <tag>`.

To tag the records that existed before, once and for each deal with the tag: list its records and add the tag to each with its type's `update <id> --add-tag <tag>`, which can be repeated.

1. `kravis project list --deal <deal> --all --limit 0`
2. `kravis task list --deal <deal> --all --limit 0` and `kravis interaction list --deal <deal> --all --limit 0`: those of its projects are included.
3. `kravis note list --related-to <deal> --limit 0`, and the same for each of its projects.
4. Tasks without a parent that come from an interaction with the tag: find them with `kravis task list --all --limit 0 --fields from`.

Review by hand an interaction or note about two deals with different tags. Each change raises the record's `updated_at`, which counts as activity of its project and deal: it shows in `kravis changes` and `kravis log`, and takes them out of `--stale` lists for a while.

## Correct a mistake

A wrong initiator, subject, deal or project of an interaction is an `update`: `kravis interaction update <interaction> --initiated-by <participant>`, `--subject`, `--deal` with `--remove-deal`, `--project` with `--remove-project`. A wrong actor cannot be updated: the record is removed and created again, leaving no record behind (the change log keeps both events): `kravis interaction delete <interaction>`, `kravis task delete <task>` or `kravis note delete <note>`, then create it with the right `--actor`. A delete of something other records refer to fails with `REFERENCED` and lists them in `details.referrers`. A delete of an interaction that has a follow-up is refused with `REFERENCED`: delete the tasks listed in `details.referrers` (one per purpose), delete the interaction, then create the interaction and those tasks again. The new task takes the interaction's single deal or project as its parent. Deactivate a user with `kravis user update <user> --live=false`. Run `kravis check` when a workspace seems damaged: it lists findings and exits with code 6.

## Who changed what

Every write leaves one event in the change log: who wrote which record, when, from which version to which, and the names of the fields that changed (never their values). For "what did the mail agent change today": `kravis log --by <user> --since 1d --limit 0`. Narrow it with `--type <type>`, `--id <id>` (one record's history) and `--until`; `--since` and `--until` take a date, an RFC 3339 time or `12h`/`7d`. `updated_by` on a record is only its last author: use the log for the rest. A write that warns `EVENT_NOT_WRITTEN` did happen; `kravis check` then reports the gap as `EVENT_MISSING`; `kravis log repair <id>` closes it, also for a deleted record.

## Catalogs

Party roles, lost reasons, purposes, channels and the other catalogs live in the workspace's `config.json`, under `catalogs`. When a value you need is missing from `details.allowed`, add it there.

## Words

Use Kravis's words: an `assignee` answers for a task (never "owner"), its `agent` carries it out (never "delegate"), a `holder` is the own organization whose records they are, and `live` says a record is still in use.
