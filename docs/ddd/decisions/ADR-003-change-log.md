# ADR-003 - The change log is one immutable object per write, in day folders, written by the store

People need to know what each agent changed, not only who changed a record last (`updated_by`). Several agents write to the same workspace at once, in a folder or in an S3-compatible bucket, and no server process may be required.

Every successful write of a record leaves one event at `events/<yyyy>/<mm>/<dd>/<instant>-ev_<typeid>.json`, written with the connector's `create`. The name is unique, so writers never contend and never retry: there is no shared file to append to. The day folders let a read of a date range list only the days it needs, on a folder and in a bucket alike, since `list` takes a prefix. The record is written first and its event second; an event that cannot be written never undoes the record, the command warns `EVENT_NOT_WRITTEN`, and `check` reports the gap by walking each record's version chain.

The store writes the events, in its create, update and remove, not the domain. Those three calls are the one place every write goes through, `init` included, and they already hold the version before and after and the actor. The domain gives the store only the type of an ID. The event holds the names of the changed fields, computed from the stored form, never their values, so the log leaks no data the records themselves no longer show.

## Considered options

- One append-only file per day or per writer: appending is not an object-store call, and a shared file needs a lock or a conditional rewrite that concurrent writers would fight over.
- Writing the event before the record, or both atomically: no invariant may need several objects to be written atomically, and an event without its write would claim a change that never happened. A missing event is the lesser failure, and `check` finds it.
- Events written by each domain command: every command would have to remember it, and the commands that call the store directly (tasks, notes, users, init) would be easy to miss.
- Object versioning in the bucket: it exists only in buckets, not in a folder, and it records bytes, not the actor and the fields.

## Consequences

- Each write costs one more `create`, and on S3 its `HEAD` (ADR-002).
- `check` reads the whole log. Until retention exists, it grows with every write.
- A record changed or removed by hand, without Kravis, shows up as a gap in `check`.
- If the first event of a record is the one missing, the chain looks like that of a record written before the log existed, and `check` does not report it.
