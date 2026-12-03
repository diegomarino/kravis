package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/diegomarino/kravis/internal/domain"
)

// referenceOut, when set, is where TestReference writes the pages of the
// CLI reference: go test ./cmd/kravis -run '^TestReference$' -args -reference <dir>.
var referenceOut = flag.String("reference", "", "write the CLI reference pages into this folder")

// refPage is one page of the reference: a command group and its record, or
// a list of commands that have no record.
type refPage struct {
	group, title string
	weight       int
	// commands, when set, are the page's commands instead of a group's.
	commands []string
	// setup runs after refWorld, so the examples have what they work on.
	setup [][]string
	// fresh skips refWorld: the examples start in an empty folder.
	fresh bool
	// file is the record's path under records/, and anchor its section's ID.
	file, anchor string
	// record is the record's Go type, whose jsonschema tags describe its fields.
	record any
	// recordID is the record the page's examples work on, shown as it is
	// right after the examples of snapshotAfter.
	recordID, snapshotAfter string
}

var refPages = []refPage{
	{title: "Workspace", weight: 4, fresh: true, commands: []string{"init", "workspace", "check", "schema", "search", "changes"}},
	{title: "Daily", weight: 5, commands: []string{"daily"}, setup: [][]string{
		append(slices.Clone(refDeal), "--manager", "us_pam"),
		{"task", "create", "--title", "Send the paper samples", "--assignee", "us_pam", "--due", "2026-11-20", "--deal", "dl_bluefield-foods"},
		{"task", "create", "--title", "Call Laura about delivery dates", "--assignee", "us_pam", "--due", "2026-11-24", "--deal", "dl_bluefield-foods"},
		{"task", "create", "--title", "Draft the contract", "--assignee", "us_pam", "--due", "2026-11-27", "--deal", "dl_bluefield-foods"},
		{"task", "create", "--title", "Schedule the first delivery", "--assignee", "us_pam", "--deal", "dl_bluefield-foods"},
		append(slices.Clone(refCall), "--deal", "dl_bluefield-foods"),
	}},
	{group: "user", title: "Users", weight: 10, file: "users/us_<key>.json", anchor: "user-file",
		record: domain.User{}, recordID: "us_pam-agent-task-worker", snapshotAfter: "user create"},
	{group: "organization", title: "Organizations", weight: 20, file: "organizations/org_<slug>.json", anchor: "organization-file",
		record: domain.Organization{}, recordID: "org_bluefield-foods", snapshotAfter: "organization create"},
	{group: "person", title: "People", weight: 30, file: "people/pe_<slug>.json", anchor: "person-file",
		record: domain.Person{}, recordID: "pe_laura-mendez", snapshotAfter: "person create",
		setup: [][]string{{"person", "affiliation", "add", "pe_laura-mendez", "org_bluefield-foods", "--title", "Head of Purchasing"}}},
	{group: "interaction", title: "Interactions", weight: 40, file: "interactions/<yyyy-mm>/it_<yyyy-mm-dd>-<slug>.json",
		anchor: "interaction-file", record: domain.Interaction{}, recordID: "it_2026-11-10-intro-call", snapshotAfter: "interaction update",
		setup: [][]string{refDeal}},
	{group: "task", title: "Tasks", weight: 50, file: "tasks/<yyyy-mm>/tk_<typeid>.json", anchor: "task-file",
		record: domain.Task{}, recordID: "tk_01jdx7v3k2f9q8w4e6r5t2y1u0", snapshotAfter: "task create",
		setup: [][]string{refAgent, refCall}},
	{group: "deal", title: "Deals", weight: 60, file: "deals/dl_<slug>.json", anchor: "deal-file",
		record: domain.Deal{}, recordID: "dl_bluefield-foods", snapshotAfter: "deal party add"},
	{group: "project", title: "Projects", weight: 70, file: "projects/pr_<slug>.json", anchor: "project-file",
		record: domain.Project{}, recordID: "pr_bluefield-onboarding", snapshotAfter: "project update",
		setup: [][]string{refDeal}},
	{group: "note", title: "Notes", weight: 80, file: "notes/<yyyy-mm>/nt_<typeid>.json", anchor: "note-file",
		record: domain.Note{}, recordID: "nt_01jdx7v3k2f9q8w4e6r5t2y1u1", snapshotAfter: "note update",
		setup: [][]string{refDeal}},
}

// What some pages need before their examples run.
var (
	refDeal  = []string{"deal", "create", "--party", "org_bluefield-foods", "--role", "client", "--holder-role", "seller", "--name", "Bluefield supply contract"}
	refAgent = []string{"user", "create", "pam-agent-task-worker", "--agent", "--holder", "org_dunder-mifflin", "--handler", "us_pam", "--name", "Task worker"}
	refCall  = []string{"interaction", "create", "--channel", "call", "--occurred-at", "2026-11-10T14:00:00Z", "--subject", "Intro call", "--participant", "pe_laura-mendez"}
)

// refWorld is the workspace every page starts from: Pam's Dunder Mifflin,
// with a client company and a person there.
var refWorld = [][]string{
	{"init", "--timezone", "America/New_York", "--organization", "Dunder Mifflin", "--user", "pam", "--user-name", "Pam Beesly"},
	{"organization", "create", "--name", "Bluefield Foods", "--domain", "bluefield.example"},
	{"person", "create", "--name", "Laura Mendez", "--email", "laura.mendez@bluefield.example"},
}

// TestReference builds every page of the CLI reference from the command
// tree and runs every example on it, so the reference can only show
// commands that work and output they really print.
func TestReference(t *testing.T) {
	for _, p := range refPages {
		t.Run(p.group, func(t *testing.T) {
			page := renderPage(t, p)
			if *referenceOut == "" {
				return
			}
			name := filepath.Join(*referenceOut, strings.ToLower(p.title)+".md")
			if err := os.WriteFile(name, []byte(page), 0o600); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func renderPage(t *testing.T, p refPage) string {
	t.Helper()
	e := newEnv(t)
	ids := &refIDs{}
	if !p.fresh {
		for _, args := range append(slices.Clone(refWorld), p.setup...) {
			if r := e.run(args...); r.Code != 0 {
				t.Fatalf("kravis %s: %s", strings.Join(args, " "), r.Stderr)
			}
		}
	}
	root := newApp(e.deps()).root()
	var commands []*cobra.Command
	var group *cobra.Command
	if p.commands != nil {
		for _, name := range p.commands {
			c, _, err := root.Find([]string{name})
			if err != nil {
				t.Fatal(err)
			}
			commands = append(commands, c)
		}
	} else {
		var err error
		if group, _, err = root.Find([]string{p.group}); err != nil {
			t.Fatal(err)
		}
		commands = refCommands(group)
	}
	var catalogs map[string][]string

	var sections []string
	var record string
	for _, c := range commands {
		path := strings.TrimPrefix(c.CommandPath(), "kravis ")
		if c.Long == "" || c.Example == "" {
			t.Errorf("kravis %s needs a Long and an Example for the reference", path)
			continue
		}
		if catalogs == nil && fileExists(filepath.Join(e.Workspace, "config.json")) {
			catalogs = workspaceCatalogs(t, e)
		}
		sections = append(sections, renderCommand(t, e, ids, c, path, catalogs))
		if path == p.snapshotAfter {
			var got struct{ Data json.RawMessage }
			r := e.run(p.group, "get", ids.real(p.recordID), "--full")
			if err := json.Unmarshal([]byte(r.Stdout), &got); err != nil {
				t.Fatalf("get %s: %v %s", p.recordID, err, r.Stderr)
			}
			record = pretty(ids.shown(string(got.Data)))
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "---\ntitle: %s\nweight: %d\n---\n\n# %s\n\n", p.title, p.weight, p.title)
	if group == nil {
		if len(sections) > 1 {
			b.WriteString("The commands that work on the workspace as a whole.\n")
		}
		for _, s := range sections {
			b.WriteString("\n" + s)
		}
		return b.String()
	}
	if record == "" {
		t.Errorf("no example of %q, so the page has no record to show", p.snapshotAfter)
	}
	fmt.Fprintf(&b, "%s\n\n", paragraphs(group.Long))
	fmt.Fprintf(&b, "## `%s` {#%s}\n\n```json\n%s\n```\n\n", p.file, p.anchor, record)
	b.WriteString("| Field | Description |\n|---|---|\n")
	for _, typ := range domain.Types() {
		if typ.Name == p.group {
			fmt.Fprintf(&b, "| `id` | The record's ID, `%s…`: it never changes |\n", typ.Prefix)
		}
	}
	for _, f := range describedFields(reflect.TypeOf(p.record)) {
		fmt.Fprintf(&b, "| `%s` | %s |\n", f[0], sentence(f[1]))
	}
	for _, typ := range domain.Types() {
		if typ.Name == p.group {
			fmt.Fprintf(&b, "\nThe compact view shows %s. Every record also carries `version`, `created_at`, "+
				"`created_by`, `updated_at` and `updated_by`.\n", codeList(typ.Compact))
		}
	}
	for _, s := range sections {
		b.WriteString("\n" + s)
	}
	return b.String()
}

// refCommands lists the runnable commands under group in reading order:
// create, list and get first, update and delete last.
func refCommands(group *cobra.Command) []*cobra.Command {
	var all []*cobra.Command
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden {
				continue
			}
			if sub.Runnable() && !sub.HasSubCommands() {
				all = append(all, sub)
			}
			walk(sub)
		}
	}
	walk(group)
	rank := func(c *cobra.Command) int {
		switch c.Name() {
		case "create":
			return 0
		case "list":
			return 1
		case "get":
			return 2
		case "update":
			return 4
		case "delete":
			return 5
		}
		return 3
	}
	slices.SortStableFunc(all, func(a, b *cobra.Command) int { return rank(a) - rank(b) })
	return all
}

func renderCommand(t *testing.T, e *env, ids *refIDs, c *cobra.Command, path string, catalogs map[string][]string) string {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "## kravis %s\n\n%s.\n\n", path, codeSpans(upperFirst(c.Short)))
	for _, ex := range parseExamples(c.Example) {
		if ex.note != "" {
			fmt.Fprintf(&b, "> %s\n\n", ex.note)
		}
		line, stdin := ex.joined, ""
		if echo, rest, ok := strings.Cut(line, " | "); ok && strings.HasPrefix(echo, "echo ") {
			stdin, line = splitArgs(echo)[1]+"\n", rest
		}
		r := e.runWithStdin(stdin, splitArgs(strings.TrimPrefix(ids.real(line), "kravis "))...)
		ids.learn(r.Stdout)
		refused := strings.HasPrefix(ex.note, "Refused")
		out := r.Stdout
		if refused {
			out = r.Stderr
		}
		if (r.Code != 0) != refused {
			t.Errorf("example %q exited %d: %s%s", ex.joined, r.Code, r.Stdout, r.Stderr)
		}
		fmt.Fprintf(&b, "```sh\n%s\n```\n\n```json\n%s\n```\n\n", ex.text, pretty(ids.shown(out)))
	}
	fmt.Fprintf(&b, "`%s`\n\n", c.UseLine())
	if rows := flagRows(c, catalogs); len(rows) > 0 {
		b.WriteString("| Flag | Values | Description |\n|---|---|---|\n")
		for _, row := range rows {
			b.WriteString(row + "\n")
		}
		b.WriteString("\n")
	}
	var common []string
	if c.Flags().Lookup("fields") != nil {
		common = append(common, "the [output flags](../output/#choosing-the-fields)")
	}
	if c.Flags().Lookup("limit") != nil {
		common = append(common, "the [list flags](../output/#lists)")
	}
	if len(common) > 0 {
		fmt.Fprintf(&b, "It also takes %s.\n\n", strings.Join(common, " and "))
	}
	b.WriteString(paragraphs(c.Long) + "\n")
	return b.String()
}

// commonFlags are documented once, on the output page.
var commonFlags = []string{"help", "fields", "full", "limit", "cursor", "all", "all-holders"}

// flagRows describes the command's own flags. The usage line names the
// required ones outside brackets, alone or as alternatives (--human|--agent),
// of which exactly one is required.
func flagRows(c *cobra.Command, catalogs map[string][]string) []string {
	required := requiredFlags(c.Use)
	var rows, optional []string
	c.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || slices.Contains(commonFlags, f.Name) {
			return
		}
		name := "`--" + f.Name + "`"
		group, isRequired := required["--"+f.Name]
		switch {
		case isRequired && len(group) > 1:
			name += " **required: one of " + codeList(group) + "**"
		case isRequired:
			name += " **required**"
		}
		row := fmt.Sprintf("| %s | %s | %s |", name, flagValues(c, f, catalogs), sentence(f.Usage))
		if isRequired {
			rows = append(rows, row)
		} else {
			optional = append(optional, row)
		}
	})
	return append(rows, optional...)
}

// requiredFlags maps each flag that a usage line names outside brackets to
// its group: itself, or the alternatives it is one of.
func requiredFlags(use string) map[string][]string {
	depth, outside := 0, []rune{}
	for _, r := range use {
		switch {
		case r == '[':
			depth++
		case r == ']':
			depth--
		case depth == 0:
			outside = append(outside, r)
		}
	}
	required := map[string][]string{}
	for _, token := range strings.Fields(string(outside)) {
		if !strings.HasPrefix(token, "--") {
			continue
		}
		group := strings.Split(token, "|")
		for _, f := range group {
			required[f] = group
		}
	}
	return required
}

// flagValues gives the values a flag accepts: a catalog's when it takes
// one, else what kind of value it is.
func flagValues(c *cobra.Command, f *pflag.Flag, catalogs map[string][]string) string {
	key := map[string]string{"role": "party_roles", "holder-role": "party_roles", "reason": "lost_reasons",
		"stage": "stages", "category": "stage_categories"}[f.Name]
	if vals, ok := catalogs[key]; ok {
		if f.Name == "stage" && c.Name() == "create" {
			vals = catalogs["stages_not_lost"]
		}
		out := codeList(vals)
		if f.Value.Type() == "stringArray" {
			out += ", repeatable"
		}
		return out
	}
	switch f.Value.Type() {
	case "bool":
		return "Switch"
	case "int":
		return "Number"
	case "stringArray":
		return "Text, repeatable"
	}
	if strings.HasSuffix(f.Name, "-file") {
		return "File path, or `-` for stdin"
	}
	return "Text"
}

// workspaceCatalogs reads the catalogs of the page's workspace.
func workspaceCatalogs(t *testing.T, e *env) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(e.Workspace, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Catalogs struct {
			PartyRoles  []string `json:"party_roles"`
			LostReasons []string `json:"lost_reasons"`
			Pipelines   map[string]struct {
				Stages []struct{ Name, Category string } `json:"stages"`
			} `json:"pipelines"`
		} `json:"catalogs"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{"party_roles": cfg.Catalogs.PartyRoles, "lost_reasons": cfg.Catalogs.LostReasons}
	for _, s := range cfg.Catalogs.Pipelines["default"].Stages {
		out["stages"] = append(out["stages"], s.Name)
		if s.Category != "lost" {
			out["stages_not_lost"] = append(out["stages_not_lost"], s.Name)
		}
		if !slices.Contains(out["stage_categories"], s.Category) {
			out["stage_categories"] = append(out["stage_categories"], s.Category)
		}
	}
	return out
}

// describedFields lists the JSON name and description of each field of a
// record type that its jsonschema tag describes.
func describedFields(typ reflect.Type) [][2]string {
	var out [][2]string
	for f := range typ.Fields() {
		desc, ok := strings.CutPrefix(f.Tag.Get("jsonschema"), "description=")
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		out = append(out, [2]string{name, desc})
	}
	return out
}

type example struct {
	// note is the comment above the command; one that starts with
	// "Refused" marks a command that must fail.
	note string
	// text is the command as written, and joined the same on one line.
	text, joined string
}

// parseExamples splits a cobra Example into its commands.
func parseExamples(s string) []example {
	var out []example
	var note string
	var lines []string
	flush := func() {
		if len(lines) == 0 {
			return
		}
		text := strings.Join(lines, "\n")
		joined := strings.Join(strings.Fields(strings.ReplaceAll(text, "\\\n", " ")), " ")
		out = append(out, example{note: note, text: text, joined: joined})
		note, lines = "", nil
	}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimPrefix(line, "  ")
		switch {
		case strings.TrimSpace(line) == "":
			flush()
		case strings.HasPrefix(line, "# "):
			flush()
			note = strings.TrimPrefix(line, "# ")
		default:
			lines = append(lines, line)
		}
	}
	flush()
	return out
}

// scalarList is an indented JSON array of strings, numbers or booleans.
var scalarList = regexp.MustCompile(`\[\n\s*((?:"[^"\n]*"|[\w.-]+)(?:,\n\s*(?:"[^"\n]*"|[\w.-]+))*)\n\s*\]`)

// pretty indents JSON for reading, with each list of plain values on one line.
func pretty(s string) string {
	var b bytes.Buffer
	if err := json.Indent(&b, []byte(strings.TrimSpace(s)), "", "  "); err != nil {
		return strings.TrimSpace(s)
	}
	return scalarList.ReplaceAllStringFunc(b.String(), func(m string) string {
		items := regexp.MustCompile(`,\n\s*`).Split(scalarList.FindStringSubmatch(m)[1], -1)
		return "[" + strings.Join(items, ", ") + "]"
	})
}

func paragraphs(s string) string { return codeSpans(strings.TrimSpace(s)) }

// codeTokens are what prose shows as code: commands, flags, record IDs,
// error codes and error details.
var codeTokens = regexp.MustCompile(`kravis(?: [a-z]+)+|--[a-z][a-z-]*(?:=[a-z]+)?|\b(?:dl|pe|org|us|it|tk|pr|nt|ws)_(?:[a-z0-9-]|<[a-z-]+>)*|\b[A-Z]+_[A-Z_]+\b|\bdetails\.[a-z_]+`)

func codeSpans(s string) string {
	return codeTokens.ReplaceAllStringFunc(s, func(m string) string { return "`" + m + "`" })
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// sentence turns a help fragment into a table cell: capitalized, with code
// spans for flags.
func sentence(s string) string {
	words := strings.Fields(s)
	return upperFirst(codeSpans(strings.Join(words, " ")))
}

func codeList(vals []string) string {
	quoted := make([]string, len(vals))
	for i, v := range vals {
		quoted[i] = "`" + v + "`"
	}
	return strings.Join(quoted, ", ")
}

// typeID is a generated TypeID: random, so the reference shows fixed ones.
var typeID = regexp.MustCompile(`\b(ws|tk|nt)_[0-7][0-9a-hjkmnp-tv-z]{25}\b`)

// refShownIDs are the IDs the examples use, given to generated ones in
// the order they appear.
var refShownIDs = map[string][]string{
	"ws": {"ws_01jdx7v3k2f9q8w4e6r5t2y1u9"},
	"tk": {"tk_01jdx7v3k2f9q8w4e6r5t2y1u0", "tk_01jdx7v3k2f9q8w4e6r5t2y1v1", "tk_01jdx7v3k2f9q8w4e6r5t2y1v2", "tk_01jdx7v3k2f9q8w4e6r5t2y1v3"},
	"nt": {"nt_01jdx7v3k2f9q8w4e6r5t2y1u1"},
}

// refIDs pairs each generated ID of a page with the fixed one it shows.
type refIDs struct{ toShown, toReal map[string]string }

func (r *refIDs) learn(out string) {
	if r.toShown == nil {
		r.toShown, r.toReal = map[string]string{}, map[string]string{}
	}
	for _, id := range typeID.FindAllString(out, -1) {
		if _, ok := r.toShown[id]; ok || r.toReal[id] != "" {
			continue
		}
		prefix, _, _ := strings.Cut(id, "_")
		n := 0
		for shown := range r.toReal {
			if strings.HasPrefix(shown, prefix+"_") {
				n++
			}
		}
		if n < len(refShownIDs[prefix]) {
			shown := refShownIDs[prefix][n]
			r.toShown[id], r.toReal[shown] = shown, id
		}
	}
}

func (r *refIDs) shown(s string) string {
	for real, shown := range r.toShown {
		s = strings.ReplaceAll(s, real, shown)
	}
	return s
}

func (r *refIDs) real(s string) string {
	for shown, real := range r.toReal {
		s = strings.ReplaceAll(s, shown, real)
	}
	return s
}

func fileExists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

func TestReferenceRequiredFlags(t *testing.T) {
	got := requiredFlags("create <key> --human|--agent --holder <organization> [--handler <user>] [--person <person>]")
	want := map[string][]string{"--human": {"--human", "--agent"}, "--agent": {"--human", "--agent"}, "--holder": {"--holder"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requiredFlags = %v, want %v", got, want)
	}
}
