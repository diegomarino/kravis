package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// setPrefixes writes inherited_tag_prefixes in config.json; nil removes it.
func (e *env) setPrefixes(value any) {
	e.t.Helper()
	cfg := readRecord(e.t, "config.json")
	delete(cfg, "inherited_tag_prefixes")
	if value != nil {
		cfg["inherited_tag_prefixes"] = value
	}
	writeRecord(e.t, "config.json", cfg)
}

// inheritWorld has the prefix ent- and two deals with a manager: dl_north
// (ent-north, one-off) and dl_south (ent-south).
func inheritWorld(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.mustInit()
	e.setPrefixes([]string{"ent-"})
	inheritDeals(e)
	return e
}

func inheritDeals(e *env) {
	e.t.Helper()
	e.ok("organization", "create", "--name", "Harbor Foods")
	for slug, tags := range map[string][]string{"north": {"ent-north", "one-off"}, "south": {"ent-south"}} {
		args := []string{"deal", "create", "--party", "org_harbor-foods", "--holder-role", "advisor", "--slug", slug, "--manager", userID}
		for _, tag := range tags {
			args = append(args, "--tag", tag)
		}
		e.ok(args...)
	}
}

// bucketInheritWorld is inheritWorld in a bucket.
func bucketInheritWorld(t *testing.T) *env {
	t.Helper()
	b := newBucketEnv(t, "fake")
	e := b.env
	e.mustInit()
	c := b.conn()
	raw, token, err := c.Get("config.json")
	must(t, err)
	var cfg map[string]any
	must(t, json.Unmarshal(raw, &cfg))
	cfg["inherited_tag_prefixes"] = []string{"ent-"}
	raw, err = json.Marshal(cfg)
	must(t, err)
	_, err = c.Replace("config.json", raw, token)
	must(t, err)
	inheritDeals(e)
	return e
}

// created runs a create and returns the record's ID, checking its tags.
func created(e *env, want string, args ...string) string {
	e.t.Helper()
	rec := outcomeOf(e.t, e.ok(args...), "created")
	wantTags(e, rec, want, args)
	return rec["id"].(string)
}

func wantTags(e *env, rec map[string]any, want string, args []string) {
	e.t.Helper()
	got := ""
	if rec["tags"] != nil {
		got = strings.Trim(fmt.Sprint(rec["tags"]), "[]")
	}
	if got != want {
		e.t.Errorf("%v: tags %q, want %q", args, got, want)
	}
}

func task(args ...string) []string {
	return append([]string{"task", "create", "--title", "Send deck", "--assignee", userID}, args...)
}

func meeting(subject string, args ...string) []string {
	return append([]string{"interaction", "create", "--channel", "email", "--occurred-at", "2026-11-23T10:00:00Z",
		"--subject", subject, "--participant", "org_harbor-foods"}, args...)
}

// Only tags with a configured prefix are inherited, only by a create: no
// update copies or removes one, and the next task of a series copies the
// previous task instead of inheriting again.
func TestWORKSPACE_INV_19_OnlyACreateInheritsAndOnlyTagsWithAPrefix(t *testing.T) {
	e := inheritWorld(t)
	id := created(e, "ent-north", task("--deal", "dl_north")...)
	pr := created(e, "ent-north", "project", "create", "--name", "Data room", "--deal", "dl_north")
	it := created(e, "", meeting("Cold call")...)
	series := created(e, "ent-north", task("--deal", "dl_north", "--due", "2026-12-01", "--recurrence", "FREQ=MONTHLY")...)

	// The log names tags among the fields the create set.
	if ev := e.ok("log", "--id", id)["data"].([]any)[0].(map[string]any); !strings.Contains(fmt.Sprint(ev["fields"]), "tags") {
		t.Errorf("event %v", ev)
	}
	// Neither a link added later nor a change of the parent touches the tags.
	e.ok("interaction", "update", it, "--deal", "dl_north")
	e.ok("project", "update", pr, "--deal", "dl_south")
	e.ok("deal", "update", "dl_north", "--add-tag", "ent-late", "--remove-tag", "ent-north")
	wantTags(e, data(t, e.ok("interaction", "get", it, "--full")), "", []string{it})
	wantTags(e, data(t, e.ok("project", "get", pr, "--full")), "ent-north", []string{pr})
	wantTags(e, data(t, e.ok("task", "get", id, "--full")), "ent-north", []string{id})
	// A task of the project takes the project's tags, not its deal's.
	created(e, "ent-north", task("--project", pr)...)

	// Nor does the next task of a series inherit again.
	e.ok("task", "status", series, "done")
	list := e.ok("task", "list", "--series", series, "--fields", "tags")["data"].([]any)
	if len(list) != 1 {
		t.Fatalf("series %v", list)
	}
	wantTags(e, list[0].(map[string]any), "ent-north", []string{"next of", series})
}

// Each type inherits from its direct parents, the union of them all, and
// --tag adds to it; a task without a parent inherits from its interaction.
func TestWORKSPACE_AC_28_ACreateInheritsFromItsDirectParents(t *testing.T) {
	for _, kind := range []string{"local", "fake"} {
		t.Run(kind, func(t *testing.T) {
			var e *env
			if kind == "local" {
				e = inheritWorld(t)
			} else {
				e = bucketInheritWorld(t)
			}
			pr := created(e, "ent-north", "project", "create", "--name", "Data room", "--deal", "dl_north")
			created(e, "ent-north", task("--deal", "dl_north")...)
			created(e, "ent-north", task("--project", pr)...)
			created(e, "ent-north urgent", task("--deal", "dl_north", "--tag", "urgent")...)
			created(e, "ent-north ent-south", task("--deal", "dl_north", "--tag", "ent-south")...)
			created(e, "", task("--related", "dl_north")...)

			both := created(e, "ent-north ent-south", meeting("Both", "--project", pr, "--deal", "dl_south")...)
			created(e, "ent-south", task("--interaction", both, "--deal", "dl_south")...)
			// With a parent, given or taken from the interaction, the
			// interaction's own tags do not count.
			one := created(e, "ent-north ent-other", meeting("One", "--deal", "dl_north", "--tag", "ent-other")...)
			created(e, "ent-north", task("--interaction", one)...)
			alone := created(e, "ent-south one-off", meeting("Alone", "--tag", "ent-south", "--tag", "one-off")...)
			created(e, "ent-south", task("--interaction", alone)...)

			r := e.runWithStdin("Both lines.\n", "note", "create", "--subject", "org_harbor-foods", "--subject", pr, "--subject", "dl_south",
				"--tag", "topic", "--text-file", "-")
			if r.Code != 0 {
				t.Fatalf("note create: %s", r.Stderr)
			}
			wantTags(e, data(t, r.JSON(t)), "ent-north ent-south topic", []string{"note"})

			// The filter finds them by their own tags.
			if out := e.ok("task", "list", "--tag", "ent-south", "--count"); out["total"] != 3.0 {
				t.Errorf("task list --tag ent-south: %v", out["total"])
			}
		})
	}
}

// A repeated create compares only the tags it was given: it finds its record
// after the parent gained a tag or the record lost an inherited one.
func TestWORKSPACE_AC_29_ARepeatedCreateComparesOnlyTheTagsGiven(t *testing.T) {
	e := inheritWorld(t)
	first := meeting("Kickoff", "--deal", "dl_north", "--ref", "email:message:kickoff@example.com")
	it := created(e, "ent-north", first...)
	follow := task("--interaction", it, "--tag", "urgent")
	id := created(e, "ent-north urgent", follow...)
	e.ok("deal", "update", "dl_north", "--add-tag", "ent-late")
	e.ok("task", "update", id, "--remove-tag", "ent-north")
	e.ok("interaction", "update", it, "--remove-tag", "ent-north")
	outcomeOf(t, e.ok(first...), "existing")
	outcomeOf(t, e.ok(follow...), "existing")
	wantTags(e, data(t, e.ok("task", "get", id, "--full")), "urgent", follow)
	wantTags(e, data(t, e.ok("interaction", "get", it, "--full")), "", first)
	// A tag given that the record lacks is still a conflict, inherited or not.
	e.refused("DEDUP_CONFLICT", 4, append(first, "--tag", "ent-north")...)
	e.refused("DEDUP_CONFLICT", 4, append(follow, "--tag", "ent-north")...)
}

// A parent's tag that the catalog dropped, or that is malformed, is left out
// and never blocks the create; without prefixes nothing is inherited, and a
// malformed prefix makes config.json invalid.
func TestWORKSPACE_AC_30_InheritanceFollowsTheCatalogAndTheConfiguration(t *testing.T) {
	e := inheritWorld(t)
	path := "records/deals/dl_north.json"
	rec := readRecord(t, path)
	rec["tags"] = []string{"ent-", "ent-Bad", "ent-dropped", "ent-north"}
	writeRecord(t, path, rec)
	e.setCatalog("tags", []string{"ent-north", "ent-south"})
	created(e, "ent-north", task("--deal", "dl_north")...)
	e.refused("INVALID_VALUE", 2, task("--deal", "dl_north", "--tag", "ent-dropped")...)
	e.setCatalog("tags", nil)

	for _, none := range []any{nil, []string{}} {
		e.setPrefixes(none)
		created(e, "", task("--deal", "dl_south")...)
	}
	e.setPrefixes([]string{"one-", "ent-"})
	created(e, "ent-south", task("--deal", "dl_south")...)

	for _, bad := range [][]string{{"ent"}, {"Ent-"}, {"-"}, {""}, {"ent--"}, {"ent-", "ent-"}} {
		e.setPrefixes(bad)
		e.refused("STORAGE_UNAVAILABLE", 5, task("--deal", "dl_south")...)
		if r := e.run("check"); r.Code != 6 || !strings.Contains(r.Stdout, "WORKSPACE_FILE_INVALID") {
			t.Errorf("%q: check %d %s", bad, r.Code, r.Stdout)
		}
	}
}
