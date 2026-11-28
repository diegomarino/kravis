#!/usr/bin/env bash
# Publish every page of both sites as plain Markdown next to its HTML, and
# an index of them at /llms.txt (https://llmstxt.org), for agents.
# Usage: llms.sh <manual content> <reference content> <public>
set -euo pipefail
manual=$1 reference=$2 public=$3
base=https://diegomarino.github.io/kravis

# strip drops the front matter and Hugo shortcodes, and returns the title.
strip() { awk 'NR==1 && /^---$/ {fm=1; next} fm && /^---$/ {fm=0; next} !fm && !/^\{\{</' "$1" | sed -E 's/ \{#[a-z-]+\}$//'; }
title() { sed -n 's/^title: //p' "$1" | head -1; }

{
  echo "# Kravis"
  echo
  echo "> A local-first CRM for agents: a Go CLI that keeps one JSON file per record, in a folder you own."
  echo
  echo "If Kravis is installed, \`kravis <command> --help\` and \`kravis schema <type>\` are the source of truth: they describe the binary you run. These pages say the same, for when it is not installed yet."
  echo
  echo "## CLI reference"
  echo
  strip "$reference/_index.md" > "$public/reference/index.md"
  echo "- [Introduction]($base/reference/index.md): how to read the reference, and the record IDs"
  for page in $(grep -l '^weight:' "$reference"/*.md | xargs grep -H '^weight:' | sort -t: -k3 -n | cut -d: -f1); do
    name=$(basename "$page" .md)
    strip "$page" > "$public/reference/$name.md"
    echo "- [$(title "$page")]($base/reference/$name.md)"
  done
  echo
  echo "## Documentation"
  echo
  for name in quickstart skill cli storage glossary development; do
    page="$manual/docs/$name.md"
    [[ "$name" == cli ]] && page="$manual/docs/cli/_index.md"
    [[ "$name" == skill ]] && page="$manual/docs/skill/_index.md"
    strip "$page" > "$public/docs/$name.md"
    echo "- [$(title "$page")]($base/docs/$name.md)"
  done
} > "$public/llms.txt"
