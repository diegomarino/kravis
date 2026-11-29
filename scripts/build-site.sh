#!/usr/bin/env bash
# Build the manual (Hextra) into public/ and the CLI reference (DocuAPI)
# into public/reference/. Both take their colors from site/tokens.css.
set -euo pipefail
root=$(pwd)
stage=$(mktemp -d)
manual="$stage/manual"
reference="$stage/reference"
cp -R site/manual "$manual"
cp -R site/reference "$reference"
cat site/tokens.css site/manual/assets/css/custom.css > "$manual/assets/css/custom.css"
cat site/tokens.css site/reference/assets/css/docuapi/vars-custom.css > "$reference/assets/css/docuapi/vars-custom.css"

# Manual: the docs and the glossary.
mkdir -p "$manual/content/docs/cli" "$manual/static/assets" "$manual/themes"
cp docs/assets/*.svg docs/assets/*.png "$manual/static/assets/"
for page in docs/*.md GLOSSARY.md; do
  name=$(basename "$page" .md | tr '[:upper:]' '[:lower:]')
  title=$(head -1 "$page" | sed 's/^# //')
  if [[ "$page" == GLOSSARY.md ]]; then title=Glossary; fi
  if [[ "$page" == docs/cli.md ]]; then name=cli/_index; fi
  { printf '%s\n' '---' "title: $title" '---'; if [[ "$name" == quickstart ]]; then echo '{{< quickstart-marker >}}'; fi; tail -n +2 "$page" | sed -E 's#]\(\.\./#](https://github.com/diegomarino/kravis/blob/main/#g; s@cli/([a-z]+)[.]md@../cli/\1/@g'; } > "$manual/content/docs/$name.md"
done
printf '%s\n' '---' 'title: Documentation' '---' > "$manual/content/docs/_index.md"

# The agent skill, from skills/kravis: SKILL.md and its references, with
# the install line the README keeps at the released version.
mkdir -p "$manual/content/docs/skill"
install=$(grep -m1 'npx skills add' README.md)
description=$(sed -n 's/^description: //p' skills/kravis/SKILL.md)
{
  printf '%s\n' '---' 'title: Agent skill' 'weight: 1' '---'
  printf '%s\n\n' "The skill teaches your agent the commands, the flags and what to do on an error. Its own description:"
  printf '> %s\n\n' "$description"
  printf '%s\n\n%s\n%s\n%s\n\n' "Install it:" '```sh' "$install" '```'
  awk 'NR==1 && /^---$/ {fm=1; next} fm && /^---$/ {fm=0; next} !fm' skills/kravis/SKILL.md | awk 'h == 0 && /^# / {h = 1; next} {print}' | sed -E 's@\]\(references/([a-z-]+)\.md\)@](\1/)@g'
} > "$manual/content/docs/skill/_index.md"
for page in skills/kravis/references/*.md; do
  { printf '%s\n' '---' "title: $(head -1 "$page" | sed 's/^# //')" '---'; tail -n +2 "$page"; } > "$manual/content/docs/skill/$(basename "$page")"
done
git clone -q -c advice.detachedHead=false --depth 1 --branch v0.13.0 https://github.com/imfing/hextra "$manual/themes/hextra"
hugo --source "$manual" --destination "$root/public" --minify

# Reference: the shared pages in site/reference/content, and one page per
# command group, generated from the command tree with every example run.
go test ./cmd/kravis -run '^TestReference$' -count=1 -args -reference "$reference/content" >/dev/null
(cd "$reference" && hugo mod init kravis-reference >/dev/null 2>&1 && hugo mod get github.com/bep/docuapi/v3@v3.0.0 >/dev/null)
hugo --source "$reference" --destination "$root/public/reference" --minify

# Agents: plain Markdown of every page, indexed at /llms.txt.
bash scripts/llms.sh "$manual/content" "$reference/content" "$root/public"

# Search: one Pagefind index over both sites, their content only: the
# manual's <main id=content> and the reference's <div class=content>.
find "$root/public" -name index.html -exec sed -i.bak -e 's/<main id=content /<main id=content data-pagefind-body /' -e 's/<div class=content>/<div class=content data-pagefind-body>/' {} +
find "$root/public" -name 'index.html.bak' -delete
npx -y pagefind@1.6.0 --site "$root/public" >/dev/null
