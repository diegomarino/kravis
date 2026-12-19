package main

import (
	"encoding/json"
	"fmt"
	"slices"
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

// inherited is the inherited tags of a record as "id:tag,tag id:tag", in
// the order the view gives them.
func inherited(e *env, typ, id string) string {
	e.t.Helper()
	return inheritedText(data(e.t, e.ok(typ, "get", id, "--fields", "inherited_tags")))
}

func inheritedText(d map[string]any) string {
	var parts []string
	list, _ := d["inherited_tags"].([]any)
	for _, x := range list {
		m := x.(map[string]any)
		var tags []string
		for _, t := range m["tags"].([]any) {
			tags = append(tags, t.(string))
		}
		parts = append(parts, m["id"].(string)+":"+strings.Join(tags, ","))
	}
	return strings.Join(parts, " ")
}

func wantInherited(e *env, typ, id, want string) {
	e.t.Helper()
	if got := inherited(e, typ, id); got != want {
		e.t.Errorf("%s %s inherits %q, want %q", typ, id, got, want)
	}
}

// Inherited tags are worked out on every read and never stored: they follow
// at once a change of the tags above or of a link, an update of the record
// cannot remove them, and the next task of a series copies only the own tags.
func TestWORKSPACE_INV_19_InheritedTagsAreWorkedOutOnRead(t *testing.T) {
	e := inheritWorld(t)
	id := created(e, "", task("--deal", "dl_north")...)
	wantInherited(e, "task", id, "dl_north:ent-north")
	if _, ok := readRecord(t, taskFile(t, id))["inherited_tags"]; ok {
		t.Error("the task file stores inherited tags")
	}

	pr := created(e, "", "project", "create", "--name", "Data room", "--deal", "dl_north")
	sub := created(e, "", task("--project", pr)...)
	wantInherited(e, "task", sub, "dl_north:ent-north")
	e.ok("project", "update", pr, "--add-tag", "ent-data")
	wantInherited(e, "task", sub, pr+":ent-data dl_north:ent-north")
	e.ok("deal", "update", "dl_north", "--add-tag", "ent-late", "--remove-tag", "ent-north")
	wantInherited(e, "task", sub, pr+":ent-data dl_north:ent-late")
	e.ok("project", "update", pr, "--deal", "dl_south")
	wantInherited(e, "task", sub, pr+":ent-data dl_south:ent-south")
	e.ok("task", "update", sub, "--remove-tag", "ent-data")
	wantInherited(e, "task", sub, pr+":ent-data dl_south:ent-south")

	series := created(e, "urgent", task("--deal", "dl_south", "--due", "2026-12-01", "--recurrence", "FREQ=MONTHLY", "--tag", "urgent")...)
	e.ok("task", "status", series, "done")
	list := e.ok("task", "list", "--series", series, "--fields", "tags")["data"].([]any)
	if len(list) != 1 {
		t.Fatalf("series %v", list)
	}
	next := list[0].(map[string]any)
	wantTags(e, next, "urgent", []string{"next of", series})
	if got := inheritedText(next); got != "dl_south:ent-south" {
		t.Errorf("next of the series inherits %q", got)
	}
}

// Each type inherits through its parents, up the whole chain, each record
// once, nearest first and by ID; related records are no parents.
func TestWORKSPACE_AC_28_EachTypeInheritsThroughItsParents(t *testing.T) {
	for _, kind := range []string{"local", "fake"} {
		t.Run(kind, func(t *testing.T) {
			var e *env
			if kind == "local" {
				e = inheritWorld(t)
			} else {
				e = bucketInheritWorld(t)
			}
			const org, ana = "org_harbor-foods", "pe_ana-ruiz"
			e.ok("organization", "update", org, "--add-tag", "ent-harbor", "--add-tag", "client")
			e.ok("person", "create", "--name", "Ana Ruiz", "--tag", "ent-ana")
			e.ok("person", "affiliation", "add", ana, org)
			if got := inheritedText(data(t, e.ok("organization", "get", org, "--full"))); got != "" {
				t.Errorf("an organization inherits %q", got)
			}
			wantInherited(e, "person", ana, org+":ent-harbor")
			wantInherited(e, "deal", "dl_north", org+":ent-harbor")

			pr := created(e, "", "project", "create", "--name", "Data room", "--deal", "dl_north")
			wantInherited(e, "project", pr, "dl_north:ent-north "+org+":ent-harbor")
			inProject := created(e, "", task("--project", pr)...)
			wantInherited(e, "task", inProject, "dl_north:ent-north "+org+":ent-harbor")

			call := created(e, "", meeting("Call", "--participant", ana, "--deal", "dl_south")...)
			wantInherited(e, "interaction", call, "dl_south:ent-south "+org+":ent-harbor "+ana+":ent-ana")
			// With a parent, given or taken from the interaction, the
			// interaction does not count.
			fromCall := created(e, "", task("--interaction", call, "--deal", "dl_north")...)
			wantInherited(e, "task", fromCall, "dl_north:ent-north "+org+":ent-harbor")
			alone := created(e, "ent-call", meeting("Alone", "--tag", "ent-call")...)
			fromAlone := created(e, "", task("--interaction", alone)...)
			wantInherited(e, "task", fromAlone, alone+":ent-call "+org+":ent-harbor")
			related := created(e, "", task("--related", "dl_north")...)
			wantInherited(e, "task", related, "")

			r := e.runWithStdin("About Ana.\n", "note", "create", "--subject", ana, "--subject", pr, "--text-file", "-")
			if r.Code != 0 {
				t.Fatalf("note create: %s", r.Stderr)
			}
			wantInherited(e, "note", data(t, r.JSON(t))["id"].(string), ana+":ent-ana dl_north:ent-north "+org+":ent-harbor")

			if out := e.ok("task", "list", "--tag", "ent-harbor", "--count"); out["total"] != 3.0 {
				t.Errorf("task list --tag ent-harbor: %v", out["total"])
			}
		})
	}
}

// A repeated create compares the tags given only with the record's own tags.
func TestWORKSPACE_AC_29_ARepeatedCreateComparesOnlyTheOwnTags(t *testing.T) {
	e := inheritWorld(t)
	first := meeting("Kickoff", "--deal", "dl_north", "--ref", "email:message:kickoff@example.com")
	it := created(e, "", first...)
	follow := task("--interaction", it, "--tag", "urgent")
	created(e, "urgent", follow...)
	e.ok("deal", "update", "dl_north", "--add-tag", "ent-late")
	outcomeOf(t, e.ok(first...), "existing")
	outcomeOf(t, e.ok(follow...), "existing")
	// A tag given that the record only inherits is not one it has.
	e.refused("DEDUP_CONFLICT", 4, append(slices.Clone(first), "--tag", "ent-north")...)
	e.refused("DEDUP_CONFLICT", 4, append(slices.Clone(follow), "--tag", "ent-north")...)
}

// A tag above that the catalog dropped, or that is malformed, is not
// inherited and is no error; without prefixes nothing is inherited, and a
// malformed prefix makes config.json invalid.
func TestWORKSPACE_AC_30_InheritanceFollowsTheCatalogAndTheConfiguration(t *testing.T) {
	e := inheritWorld(t)
	path := "records/deals/dl_north.json"
	rec := readRecord(t, path)
	rec["tags"] = []string{"ent-", "ent-Bad", "ent-dropped", "ent-north"}
	writeRecord(t, path, rec)
	e.setCatalog("tags", []string{"ent-north", "ent-south"})
	id := created(e, "", task("--deal", "dl_north")...)
	wantInherited(e, "task", id, "dl_north:ent-north")
	e.refused("INVALID_VALUE", 2, task("--deal", "dl_north", "--tag", "ent-dropped")...)
	e.setCatalog("tags", nil)
	wantInherited(e, "task", id, "dl_north:ent-dropped,ent-north")

	for _, none := range []any{nil, []string{}} {
		e.setPrefixes(none)
		wantInherited(e, "task", id, "")
	}
	e.setPrefixes([]string{"one-", "ent-"})
	south := created(e, "", task("--deal", "dl_south")...)
	wantInherited(e, "task", south, "dl_south:ent-south")

	for _, bad := range [][]string{{"ent"}, {"Ent-"}, {"-"}, {""}, {"ent--"}, {"ent-", "ent-"}} {
		e.setPrefixes(bad)
		e.refused("STORAGE_UNAVAILABLE", 5, task("--deal", "dl_south")...)
		if r := e.run("check"); r.Code != 6 || !strings.Contains(r.Stdout, "WORKSPACE_FILE_INVALID") {
			t.Errorf("%q: check %d %s", bad, r.Code, r.Stdout)
		}
	}
}

// Own and inherited tags are shown apart, whenever the tags are; lists and
// search match a record by either.
func TestWORKSPACE_AC_31_InheritedTagsAreShownApartAndMatchedAlike(t *testing.T) {
	e := inheritWorld(t)
	id := created(e, "", task("--deal", "dl_north")...)
	if _, ok := data(t, e.ok("task", "get", id))["inherited_tags"]; ok {
		t.Error("the compact view shows inherited tags")
	}
	for _, args := range [][]string{{"--fields", "tags"}, {"--fields", "inherited_tags"}, {"--full"}} {
		if got := inheritedText(data(t, e.ok(append([]string{"task", "get", id}, args...)...))); got != "dl_north:ent-north" {
			t.Errorf("%v: %q", args, got)
		}
	}
	updated := data(t, e.ok("task", "update", id, "--add-tag", "urgent"))
	wantTags(e, updated, "urgent", []string{"update"})
	if got := inheritedText(updated); got != "dl_north:ent-north" {
		t.Errorf("update shows %q", got)
	}

	if out := e.ok("task", "list", "--tag", "ent-north", "--tag", "urgent", "--count"); out["total"] != 1.0 {
		t.Errorf("--tag ent-north --tag urgent: %v", out["total"])
	}
	if out := e.ok("task", "list", "--any-tag", "ent-south", "--any-tag", "ent-north", "--count"); out["total"] != 1.0 {
		t.Errorf("--any-tag: %v", out["total"])
	}

	hits := e.ok("search", "north", "--type", "task")["data"].([]any)
	if len(hits) != 1 || !strings.Contains(fmt.Sprint(hits[0].(map[string]any)["matches"]), "inherited_tags") {
		t.Errorf("search north: %v", hits)
	}
	e.ok("person", "create", "--name", "Ana Ruiz")
	e.ok("person", "affiliation", "add", "pe_ana-ruiz", "org_harbor-foods")
	hits = e.ok("search", "harbor", "ana", "--type", "person")["data"].([]any)
	if len(hits) != 1 || !strings.Contains(fmt.Sprint(hits[0].(map[string]any)["matches"]), "organizations") {
		t.Errorf("search harbor ana: %v", hits)
	}
}

// People and organizations have tags, shared by every holder and checked
// against the workspace's tag catalog.
func TestDIRECTORY_INV_05_PeopleAndOrganizationsHaveTags(t *testing.T) {
	e := newEnv(t)
	e.mustInit()
	org := created(e, "client", "organization", "create", "--name", "Acme", "--domain", "acme.example", "--tag", "client")
	pe := created(e, "fund-investor", "person", "create", "--name", "Ana", "--email", "ana@acme.example", "--tag", "fund-investor")

	outcomeOf(t, e.ok("organization", "create", "--name", "Acme", "--domain", "acme.example"), "existing")
	e.refused("DEDUP_CONFLICT", 4, "organization", "create", "--name", "Acme", "--domain", "acme.example", "--tag", "other")
	e.refused("DEDUP_CONFLICT", 4, "person", "create", "--email", "ana@acme.example", "--tag", "other")

	wantTags(e, data(t, e.ok("organization", "update", org, "--add-tag", "fund-investor")), "client fund-investor", []string{org})
	wantTags(e, data(t, e.ok("person", "update", pe, "--tags", "")), "", []string{pe})
	e.refused("INVALID_VALUE", 2, "person", "update", pe, "--tags", "a", "--add-tag", "b")
	if out := e.ok("organization", "list", "--tag", "fund-investor", "--count"); out["total"] != 1.0 {
		t.Errorf("organization list --tag: %v", out["total"])
	}

	e.setCatalog("tags", []string{"client", "fund-investor"})
	e.refused("INVALID_VALUE", 2, "person", "update", pe, "--add-tag", "other")
	e.refused("INVALID_VALUE", 2, "organization", "list", "--tag", "other")
	e.setCatalog("tags", []string{"fund-investor"})
	if r := e.run("check"); r.Code != 6 || !strings.Contains(r.Stdout, "VALUE_NOT_IN_CATALOG") || !strings.Contains(r.Stdout, org) {
		t.Errorf("check %d %s", r.Code, r.Stdout)
	}
}
