---
title: Errors and exit codes
weight: 3
---

# Errors and exit codes

An error is one JSON object on stderr, with a stable `code`, a `message`, the `details` that explain it and, when the next step is not obvious, a `hint`. `retryable` is `true` only when trying again can succeed.

```json
{
  "error": {
    "code": "INVALID_VALUE",
    "message": "moving a deal to the lost stage \"lost\" needs a lost reason",
    "details": {
      "field": "reason",
      "allowed": ["price", "timing", "competitor", "no-decision", "ghosting", "fit", "other"]
    },
    "retryable": false,
    "hint": "pass --reason with one of the allowed lost reasons"
  }
}
```

## Exit codes

| Code | Meaning |
|---|---|
| `0` | Success, including `existing` and `unchanged` |
| `1` | Internal failure |
| `2` | Usage or validation error |
| `3` | Not found |
| `4` | Conflict: a version, or an incompatible deduplication |
| `5` | Storage unavailable, or an I/O error |
| `6` | `kravis check` found issues: they are data on stdout, not an error |

## Error codes

| Code | Exit | When |
|---|---|---|
| `INVALID_VALUE` | 2 | A value outside its catalog or format. `details.allowed` lists the valid ones |
| `UNKNOWN_FIELD` | 2 | A flag or field the command does not define |
| `MISSING_ACTOR` | 2 | A write without an actor |
| `ACTOR_NOT_LIVE` | 2 | The actor does not exist or is not live |
| `HOLDER_MISMATCH` | 2 | A link to a record of another holder. `details.field` names the link |
| `WORKSPACE_EXISTS` | 2 | `init` with data that does not match the existing workspace |
| `NOT_FOUND` | 3 | The ID or alias does not exist |
| `VERSION_CONFLICT` | 4 | The record kept changing during three attempts. Retryable |
| `DEDUP_CONFLICT` | 4 | The natural key exists with contradicting data |
| `REFERENCED` | 4 | A delete of a record others refer to. `details.referrers` lists them |
| `STORAGE_UNAVAILABLE` | 5 | The workspace cannot be read or written. Retryable, unless no workspace exists |
| `INTERNAL` | 1 | An unexpected failure inside Kravis |
