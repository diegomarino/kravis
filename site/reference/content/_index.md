---
title: Introduction
---

# Introduction

This is the reference for every `kravis` command: what it does, the arguments and flags it takes, the values they accept, and what it prints. Every example on the right is the real output of the command.

New to Kravis? Start with the [quickstart](../docs/quickstart/). For the ideas behind the records, read the [manual](../).

```sh
go install github.com/diegomarino/kravis/cmd/kravis@latest
kravis --version
```

## Reading a usage line

| Notation | Meaning |
|---|---|
| `<deal>` | An argument you replace: here, a deal ID |
| `[--name <name>]` | Optional |
| `--role <role>…` | Repeatable: pass it once per value |
| `a\|b` | One of the two |

## Record IDs

Every record has a stable ID with a prefix that names its type. You can pass a person's email wherever a person ID is accepted.

| Prefix | Type | Example |
|---|---|---|
| `us_` | User | `us_pam` |
| `org_` | Organization | `org_bluefield-foods` |
| `pe_` | Person | `pe_laura-mendez` |
| `it_` | Interaction | `it_2026-11-10-intro-call` |
| `tk_` | Task | `tk_01jdx7v3k2f9q8w4e6r5t2y1u0` |
| `dl_` | Deal | `dl_bluefield-foods` |
| `pr_` | Project | `pr_bluefield-onboarding` |
| `nt_` | Note | `nt_01jdx7v3k2f9q8w4e6r5t2y1u0` |
