package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// tagsOf is the tags of a task as stored.
func tagsOf(t *testing.T, e *env, id string) []string {
	t.Helper()
	var out []string
	for _, v := range data(t, e.ok("task", "get", id, "--fields", "tags"))["tags"].([]any) {
		out = append(out, v.(string))
	}
	return out
}

// retry runs a write again while it fails with VERSION_CONFLICT, as an agent
// does with a retryable error.
func retry(e *env, args ...string) {
	e.t.Helper()
	for range 20 {
		r := e.run(args...)
		if r.Code == 0 {
			return
		}
		if !strings.Contains(r.Stderr, "VERSION_CONFLICT") {
			e.t.Errorf("%v: code %d, stderr %q", args, r.Code, r.Stderr)
			return
		}
	}
	e.t.Errorf("%v: still VERSION_CONFLICT after 20 runs", args)
}

// Two writers add tags to one task at the same time, a-<n> and b-<n>: every
// tag of both remains, on the local connector and on a bucket.
func TestWORKSPACE_AC_23_ConcurrentTagAddsBothRemain(t *testing.T) {
	envs := map[string]func(t *testing.T) *env{
		"local": func(t *testing.T) *env { return newEnv(t) },
	}
	for _, kind := range bucketKinds {
		envs[kind] = func(t *testing.T) *env { return newBucketEnv(t, kind).env }
	}
	for name, mk := range envs {
		t.Run(name, func(t *testing.T) {
			e := mk(t)
			e.mustInit()
			id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "Water the plant"))["id"].(string)
			var want []string
			var wg sync.WaitGroup
			for _, prefix := range []string{"a", "b"} {
				for i := range 10 {
					want = append(want, fmt.Sprintf("%s-%d", prefix, i))
				}
				wg.Go(func() {
					for i := range 10 {
						retry(e, "task", "update", id, "--add-tag", fmt.Sprintf("%s-%d", prefix, i))
					}
				})
			}
			wg.Wait()
			slices.Sort(want)
			if got := tagsOf(t, e, id); !slices.Equal(got, want) {
				t.Fatalf("tags %v, want %v", got, want)
			}
		})
	}
}

// --tag a --tag b shows only the records with both; --any-tag those with
// either; the filters are echoed.
func TestWORKSPACE_AC_24_EveryTagFilterNeedsAllOfThem(t *testing.T) {
	e := newEnv(t)
	e.mustInit()
	ids := map[string]string{}
	for _, tags := range [][]string{{"a"}, {"b"}, {"a", "b"}, nil} {
		args := []string{"task", "create", "--assignee", userID, "--title", "tags " + strings.Join(tags, "+")}
		for _, tag := range tags {
			args = append(args, "--tag", tag)
		}
		ids[strings.Join(tags, "+")] = data(t, e.ok(args...))["id"].(string)
	}
	listed := func(args ...string) ([]string, map[string]any) {
		out := e.ok(append([]string{"task", "list"}, args...)...)
		var got []string
		for _, v := range out["data"].([]any) {
			got = append(got, v.(map[string]any)["id"].(string))
		}
		slices.Sort(got)
		return got, out["filters"].(map[string]any)
	}
	sorted := func(ids ...string) []string { slices.Sort(ids); return ids }
	got, filters := listed("--tag", "a", "--tag", "b")
	if !slices.Equal(got, []string{ids["a+b"]}) || fmt.Sprint(filters["tag"]) != "[a b]" {
		t.Errorf("--tag a --tag b: %v, filters %v", got, filters)
	}
	got, filters = listed("--any-tag", "a", "--any-tag", "b")
	if !slices.Equal(got, sorted(ids["a"], ids["b"], ids["a+b"])) || fmt.Sprint(filters["any_tag"]) != "[a b]" {
		t.Errorf("--any-tag a --any-tag b: %v, filters %v", got, filters)
	}
	if got, _ = listed("--tag", "a", "--any-tag", "b", "--assignee", userID); !slices.Equal(got, []string{ids["a+b"]}) {
		t.Errorf("--tag a --any-tag b --assignee: %v", got)
	}
	// Other work records filter the same way.
	if r := e.runWithStdin("Tagged.\n", "note", "create", "--subject", orgID, "--tag", "a", "--text-file", "-"); r.Code != 0 {
		t.Fatalf("note create: %s", r.Stderr)
	}
	if out := e.ok("note", "list", "--tag", "a", "--tag", "b"); out["total"] != 0.0 {
		t.Errorf("note list --tag a --tag b: %v", out)
	}
	if out := e.ok("note", "list", "--tag", "a"); out["total"] != 1.0 {
		t.Errorf("note list --tag a: %v", out)
	}
}

// With a tag catalog, a tag outside it is INVALID_VALUE on a create, an
// update and a list filter; the schema lists the catalog, and check reports
// a record that kept a tag the catalog dropped.
func TestWORKSPACE_AC_25_ATagOutsideTheCatalogIsInvalid(t *testing.T) {
	e := newEnv(t)
	e.mustInit()
	id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "Old tag", "--tag", "legacy"))["id"].(string)
	it := data(t, e.ok("interaction", "create", "--channel", "email", "--occurred-at", "2026-11-23T10:00:00Z", "--subject", "Kickoff",
		"--participant", orgID))["id"].(string)
	follow := []string{"task", "create", "--assignee", userID, "--title", "Follow up", "--interaction", it, "--tag", "legacy"}
	e.ok(follow...)
	e.setCatalog("tags", []string{"one-off", "recurring"})

	// Repeating a create stays safe after the catalog dropped its tag.
	outcomeOf(t, e.ok(follow...), "existing")

	e.refused("INVALID_VALUE", 2, "task", "list", "--tag", "x")
	e.refused("INVALID_VALUE", 2, "task", "list", "--any-tag", "x")
	e.refused("INVALID_VALUE", 2, "task", "create", "--assignee", userID, "--title", "New", "--tag", "x")
	e.refused("INVALID_VALUE", 2, "task", "update", id, "--add-tag", "x")
	e.refused("INVALID_VALUE", 2, "task", "update", id, "--tags", "x")
	e.ok("task", "list", "--tag", "recurring")

	p := obj(t, obj(t, schemaOf(t, e, "task"), "properties"), "tags")
	if en := fmt.Sprint(obj(t, p, "items")["enum"]); en != "[one-off recurring]" {
		t.Errorf("schema tags: %v", p)
	}
	r := e.run("check")
	if r.Code != 6 || !strings.Contains(r.Stdout, `VALUE_NOT_IN_CATALOG`) || !strings.Contains(r.Stdout, `\"legacy\"`) {
		t.Errorf("check: %d %s", r.Code, r.Stdout)
	}
	// A tag the catalog dropped can still be removed, and so can a malformed
	// one written by hand.
	e.ok("task", "update", id, "--remove-tag", "legacy")
	paths, _ := filepath.Glob("records/tasks/*/*.json")
	edited := 0
	for _, p := range paths {
		rec := readRecord(t, p)
		if rec["tags"] != nil {
			rec["tags"] = []string{"Urgent", "recurring"}
			writeRecord(t, p, rec)
			e.ok("task", "update", rec["id"].(string), "--remove-tag", "Urgent")
			edited++
		}
	}
	if edited != 1 {
		t.Fatalf("%d tasks edited by hand, want 1", edited)
	}
	if r := e.run("check"); r.Code != 0 {
		t.Errorf("check after removing it: %d %s", r.Code, r.Stdout)
	}
}

// Tags are kept sorted without repeats; one in any form but the canonical
// one is refused, with the canonical form in the hint when it is obvious. A
// repeated create that finds its record compares the tags it was given.
// People, organizations and users have no tags.
func TestWORKSPACE_INV_15_TagsAreCanonicalOrRefused(t *testing.T) {
	e := newEnv(t)
	e.mustInit()
	id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "T",
		"--tag", "recurring", "--tag", "one-off", "--tag", "one-off"))["id"].(string)
	if got := tagsOf(t, e, id); fmt.Sprint(got) != "[one-off recurring]" {
		t.Errorf("tags %v", got)
	}
	for bad, hint := range map[string]string{"Recurring": "use recurring", " one-off ": "use one-off", "one off": "use one-off",
		"one_off": "use one-off", "café": "use cafe", "-x": "use x", "a--b": "use a-b", "": "a tag is"} {
		eo := e.refused("INVALID_VALUE", 2, "task", "update", id, "--add-tag", bad)
		if h, _ := eo["hint"].(string); !strings.HasPrefix(h, hint) {
			t.Errorf("%q: hint %q, want it to start with %q", bad, h, hint)
		}
	}
	// A repeated create judges its tags: a bad one is refused, and one the
	// task lacks is a DEDUP_CONFLICT.
	it := data(t, e.ok("interaction", "create", "--channel", "email", "--occurred-at", "2026-11-23T10:00:00Z", "--subject", "Kickoff",
		"--participant", orgID, "--ref", "email:message:kickoff@example.com", "--tag", "recurring"))["id"].(string)
	follow := []string{"task", "create", "--assignee", userID, "--title", "Follow up", "--interaction", it, "--tag", "recurring"}
	e.ok(follow...)
	e.refused("INVALID_VALUE", 2, append(follow, "--tag", "Bad")...)
	e.refused("DEDUP_CONFLICT", 4, append(follow, "--tag", "one-off")...)
	outcomeOf(t, e.ok(follow...), "existing")
	again := []string{"interaction", "create", "--channel", "email", "--occurred-at", "2026-11-23T10:00:00Z", "--subject", "Kickoff",
		"--participant", orgID, "--ref", "email:message:kickoff@example.com"}
	outcomeOf(t, e.ok(append(again, "--tag", "recurring")...), "existing")
	e.refused("DEDUP_CONFLICT", 4, append(again, "--tag", "one-off")...)
	e.refused("INVALID_VALUE", 2, "task", "update", id, "--tags", "a", "--remove-tag", "one-off")
	e.ok("task", "update", id, "--tags", "")
	if got := data(t, e.ok("task", "get", id, "--full")); got["tags"] != nil {
		t.Errorf("--tags \"\" left %v", got["tags"])
	}
	wantError(t, e.run("person", "create", "--name", "Elena Ruiz", "--tag", "a"), "UNKNOWN_FIELD", 2)
}
