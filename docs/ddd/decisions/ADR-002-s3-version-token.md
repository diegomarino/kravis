# ADR-002 - On S3, the version token is the ETag and the Last-Modified time

A version token names one write, not the content: writing the same bytes again gives a new token. The store relies on this after a delete. Once a record's JSON is gone, a create may reuse its path, and the cleanup must leave what that create wrote even when its bytes are the same, such as a deduplication key that points to the same ID.

On an S3-compatible bucket, the ETag of a single `PutObject` is the MD5 of the content, so it names the content, not the write. The S3 connector therefore makes the token `<etag>|<Last-Modified in Unix seconds>`. Every replace sends both conditions, `If-Match: <etag>` and `If-Unmodified-Since: <time>`, and the server must meet both. Tigris ignores `If-Unmodified-Since` on a `DELETE`, so a delete reads the object's ETag and `Last-Modified` with a `HEAD`, compares them with the token, and then sends `DELETE` with `If-Match`.

A `PutObject` response has no `Last-Modified`. After each write, the connector reads it with a `HEAD` conditional on the ETag it just wrote, so the token a write returns equals the one a later `get` returns. The store compares the two, for example before it puts a sidecar back. When that `HEAD` fails, the response's `Date` takes its place. That date is no earlier than the write, so it is still a valid condition.

## Considered options

- The `Date` of the `PutObject` response, with no extra request: it can fall in a later second than `Last-Modified`, so a write's token would sometimes differ from the one `get` returns. That breaks the connector contract and the store's comparisons.
- The ETag alone: rewriting the same bytes would keep the token, and the cleanup after a delete would remove a recreated record's keys.
- Object versioning with a condition on the version ID: Tigris does not document conditions on a version ID.

## Consequences

- Each write and each delete costs one more request, a `HEAD`. Writes are few next to reads.
- Between a delete's `HEAD` and its `DELETE` there is a window of milliseconds. An object written again with the same bytes in that window can still be deleted, as in the local connector's window between its check and its rename.
- `Last-Modified` has a resolution of one second. An object deleted and created again with the same bytes within the same second keeps its old token, so a delete's cleanup could remove it. `kravis check` reports what that leaves behind.
- A write to the same object made by someone else between the `PUT` and the `HEAD`, with the same bytes, gives the `HEAD` its time. That falls in the same window as the previous consequence.
