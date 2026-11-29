---
title: Global flags and output
weight: 2
---

# Global flags and output

Off a terminal, every command prints exactly one JSON object on stdout, on one line. Errors go to stderr, so they never mix with data in a pipe. On a terminal, Kravis prints tables meant for people instead; `--output json` forces JSON there.

```json
{
  "data": { "id": "dl_bluefield-foods", "stage": "prospect" },
  "outcome": "created",
  "warnings": [{ "code": "SIMILAR_EXISTS", "details": { "id": "pe_laura-mendez" } }]
}
```

## Global flags

Every command accepts these.

| Flag | Value | Description |
|---|---|---|
| `--actor <user>` | User ID | The user who performs a write. Defaults to `KRAVIS_ACTOR`, then the local configuration |
| `--output json` | `json` | Force JSON on a terminal. `KRAVIS_OUTPUT=json` does the same |
| `--verbose` | Switch | Log what Kravis does on stderr. stdout stays one JSON object |
| `-h`, `--help` | Switch | Print help for people, as text |

## Choosing the fields

Reads and writes return a compact view of each record: its ID, its name, `live`, and a few fields per type. Two flags widen it, on every command that returns records.

| Flag | Value | Description |
|---|---|---|
| `--fields <a,b>` | Field names, comma-separated | Add these fields to the compact view |
| `--full` | Switch | Return the whole record |

```sh
kravis deal get dl_bluefield-foods \
  --fields parties
```

## The outcome of a write

Every write returns `outcome`:

| Outcome | Meaning |
|---|---|
| `created` | A new record |
| `existing` | A create found the same natural key and created nothing |
| `updated` | Something changed |
| `unchanged` | Nothing changed, and the version was not bumped |
| `deleted` | The record is gone; `data` shows it as it was |

Repeating a write with the same values is safe: it returns `unchanged` or `existing`.

## Lists

A list returns an array in `data`, with `total` and `next_cursor` beside it. `filters` echoes every filter it applied.

| Flag | Value | Description |
|---|---|---|
| `--all` | Switch | Include records that are not live |
| `--limit <n>` | Integer, default `50` | The most records to return. `0` returns them all |
| `--cursor <c>` | `next_cursor` of the previous page | Continue from there. `next_cursor` is `null` on the last page |
| `--all-holders` | Switch | Do not limit the read to the actor's holder |

```json
{
  "data": [ { "id": "dl_bluefield-foods", "name": "Bluefield supply contract" } ],
  "filters": { "holder": "org_dunder-mifflin", "live": true },
  "total": 1,
  "next_cursor": null
}
```
