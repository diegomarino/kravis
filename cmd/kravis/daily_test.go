package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diegomarino/kravis/internal/storage"
)

const samHuman = "us_sam-acme"

// dailyWorld is world on Thursday 3 December 2026, 09:00 in Madrid, with a
// second human of the same holder. Its records are a week old.
func dailyWorld(t *testing.T) *env {
	t.Helper()
	e := world(t)
	e.ok("user", "create", "sam-acme", "--human", "--holder", orgID)
	e.Now = time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	return e
}

// section is the IDs of a section of kravis daily.
func section(t *testing.T, out map[string]any, name string) []string {
	t.Helper()
	d := data(t, out)
	if name == "deals" {
		return ids(t, obj(t, d, "deals"))
	}
	return ids(t, map[string]any{"data": d[name]})
}

func wantSection(t *testing.T, out map[string]any, name string, want ...string) {
	t.Helper()
	if got := section(t, out, name); !slices.Equal(got, want) {
		t.Errorf("%s: %v, want %v", name, got, want)
	}
}

// wantChanged checks which records the changes hold, in any order.
func wantChanged(t *testing.T, out map[string]any, want ...string) {
	t.Helper()
	got := section(t, out, "changes")
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("changes: %v, want %v", got, want)
	}
}

func TestWORK_AC_09_DailyPutsEachLiveTaskInOneSection(t *testing.T) {
	e := dailyWorld(t)
	due := func(date string) string { return idOf(t, e.ok(mkTask("Task "+date, "--due", date)...)) }
	sunday, today, late, friday := due("2026-12-06"), due("2026-12-03"), due("2026-12-02"), due("2026-12-04")
	due("2026-12-07") // next Monday: in no section
	undated := []string{idOf(t, e.ok(mkTask("Undated 1")...)), idOf(t, e.ok(mkTask("Undated 2")...))}
	slices.Sort(undated)
	done := due("2026-12-03")
	e.ok("task", "status", done, "done")
	e.ok("task", "status", friday, "waiting")

	out := e.ok("daily")
	wantSection(t, out, "overdue", late)
	wantSection(t, out, "today", today)
	wantSection(t, out, "this_week", friday, sunday)
	wantSection(t, out, "undated", undated...)
	if !slices.Contains(section(t, out, "changes"), done) {
		t.Error("a task closed in the window is missing from the changes")
	}
	f := obj(t, out, "filters")
	for k, want := range map[string]any{"holder": orgID, "user": acmeHuman, "today": "2026-12-03", "week_end": "2026-12-06",
		"since": "2026-12-02T08:00:00Z", "deals_limit": float64(50)} {
		if f[k] != want {
			t.Errorf("filters.%s: %v, want %v", k, f[k], want)
		}
	}
	// Today is the workspace's: 23:30 UTC on Saturday is already Sunday in
	// Madrid, the week's last day, so nothing is left of the week.
	e.Now = time.Date(2026, 12, 5, 23, 30, 0, 0, time.UTC)
	out = e.ok("daily")
	wantSection(t, out, "overdue", late, today, friday)
	wantSection(t, out, "today", sunday)
	wantSection(t, out, "this_week")
	// --since takes the instants of kravis changes.
	for raw, want := range map[string]string{"64h": "2026-12-03T07:30:00Z", "3d": "2026-12-02T23:30:00Z",
		"2026-12-03": "2026-12-02T23:00:00Z", "2026-12-03T09:00:00+01:00": "2026-12-03T08:00:00Z"} {
		if f := obj(t, e.ok("daily", "--since", raw), "filters"); f["since"] != want {
			t.Errorf("--since %s: %v, want %s", raw, f["since"], want)
		}
	}
	if d := obj(t, e.refused("INVALID_VALUE", 2, "daily", "--since", "friday"), "details"); d["field"] != "since" {
		t.Errorf("details %v", d)
	}
}

func TestDEALS_AC_04_DailyListsLiveDealsStalestFirst(t *testing.T) {
	e := dailyWorld(t)
	base := e.Now
	deal := func(slug string, days int) string {
		e.Now = base.AddDate(0, 0, -days)
		return idOf(t, e.ok(mkDeal("--slug", slug, "--manager", acmeHuman)...))
	}
	recent, oldest, middle := deal("recent", 0), deal("oldest", 20), deal("middle", 10)
	lost := deal("lost", 30)
	e.ok("deal", "stage", lost, "lost", "--reason", "other")
	e.Now = base
	out := e.ok("daily")
	wantSection(t, out, "deals", oldest, middle, recent)
	first := obj(t, data(t, out), "deals")["data"].([]any)[0].(map[string]any)
	if first["last_activity"] != "2026-11-13T08:00:00Z" {
		t.Errorf("first deal %v", first)
	}
	out = e.ok("daily", "--deals-limit", "2")
	wantSection(t, out, "deals", oldest, middle)
	if n := obj(t, data(t, out), "deals")["total"]; n != float64(3) {
		t.Errorf("total %v", n)
	}
	wantSection(t, e.ok("daily", "--deals-limit", "0"), "deals", oldest, middle, recent)
	// A task is activity of its deal, which is no longer the stalest.
	e.ok(mkTask("Call", "--deal", oldest)...)
	wantSection(t, e.ok("daily"), "deals", middle, oldest, recent)
	if d := obj(t, e.refused("INVALID_VALUE", 2, "daily", "--deals-limit", "-1"), "details"); d["field"] != "deals-limit" {
		t.Errorf("details %v", d)
	}
}

func TestWORK_AC_10_DailyIsOneHumansUnlessTeam(t *testing.T) {
	e := dailyWorld(t)
	mine := idOf(t, e.ok(mkDeal("--slug", "mine", "--manager", acmeHuman)...))
	sams := idOf(t, e.ok(mkDeal("--slug", "sams", "--manager", samHuman)...))
	nobodys := idOf(t, e.ok(mkDeal("--slug", "nobodys")...))
	project := idOf(t, e.ok("project", "create", "--name", "Rollout", "--deal", mine))
	inDeal := idOf(t, e.ok("task", "create", "--title", "Sam in my deal", "--assignee", samHuman, "--deal", mine, "--due", "2026-12-03"))
	inProject := idOf(t, e.ok("task", "create", "--title", "Sam in my project", "--assignee", samHuman, "--project", project))
	own := idOf(t, e.ok(mkTask("My own", "--due", "2026-12-03", "--deal", sams)...))
	it := idOf(t, e.ok(record("Terms", "--deal", mine)...))
	itProject := idOf(t, e.ok(record("Rollout call", "--project", project)...))
	itSam := idOf(t, e.ok(record("Elsewhere", "--deal", sams)...))
	note := func(subject string) string {
		r := e.runWithStdin("Text of "+subject, "note", "create", "--subject", subject, "--text-file", "-")
		return idOf(t, r.JSON(t))
	}
	nDeal, nProject := note(mine), note(project)
	nPerson := note(elenaID)
	e.ok("person", "update", elenaID, "--name", "Elena R")

	check := func(out map[string]any) {
		t.Helper()
		wantSection(t, out, "today", own)
		wantSection(t, out, "undated")
		wantSection(t, out, "deals", mine)
		wantChanged(t, out, mine, project, inDeal, inProject, own, it, itProject, nDeal, nProject)
		if f := obj(t, out, "filters"); f["user"] != acmeHuman || f["holder"] != orgID {
			t.Errorf("filters %v", f)
		}
	}
	check(e.ok("daily"))
	check(e.ok(as(acmeAgent, "daily")...)) // an agent's daily is its handler's
	check(e.ok(as(samHuman, "daily", "--user", acmeHuman)...))

	out := e.ok(as(acmeAgent, "daily", "--user", samHuman)...)
	wantSection(t, out, "today", inDeal)
	wantSection(t, out, "undated", inProject)
	wantSection(t, out, "deals", sams)
	// The whole change rows: Sam's tasks, and what hangs from Sam's deal.
	wantChanged(t, out, sams, inDeal, inProject, own, itSam)

	out = e.ok("daily", "--team")
	if got := section(t, out, "deals"); len(got) != 3 || !slices.Contains(got, nobodys) {
		t.Errorf("team deals %v", got)
	}
	if got := section(t, out, "today"); len(got) != 2 {
		t.Errorf("team today %v", got)
	}
	for _, id := range []string{elenaID, nPerson} {
		if !slices.Contains(section(t, out, "changes"), id) {
			t.Errorf("team changes lack %s", id)
		}
	}
	if f := obj(t, out, "filters"); f["user"] != nil || f["holder"] != orgID {
		t.Errorf("team filters %v", f)
	}

	for _, args := range [][]string{
		{"daily", "--team", "--user", samHuman},
		{"daily", "--user", acmeAgent},
		{"daily", "--user", otherHuman},
		{"daily", "--user", ""},
	} {
		if d := obj(t, e.refused("INVALID_VALUE", 2, args...), "details"); d["field"] != "user" {
			t.Errorf("%v: details %v", args, d)
		}
	}
	if d := obj(t, e.refused("NOT_FOUND", 3, "daily", "--user", "us_nobody"), "details"); d["field"] != "user" {
		t.Errorf("details %v", d)
	}

	// Without an actor, --user gives the holder and --team has no limit.
	must(t, os.Remove(filepath.Join(e.Home, localConfigRel())))
	e.refused("MISSING_ACTOR", 2, "daily")
	check(e.ok("daily", "--user", acmeHuman))
	if f := obj(t, e.ok("daily", "--team"), "filters"); f["holder"] != nil {
		t.Errorf("filters without an actor %v", f)
	}
}

func TestWORKSPACE_AC_27_DailyFiltersEverySectionByOwnOrInheritedTags(t *testing.T) {
	e := dailyWorld(t)
	e.setPrefixes([]string{"ent-"})
	deal := idOf(t, e.ok(mkDeal("--slug", "tagged", "--manager", acmeHuman, "--tag", "ent-north")...))
	e.ok(mkDeal("--slug", "untagged", "--manager", acmeHuman)...)
	var both []string
	for _, due := range []string{"2026-12-02", "2026-12-03", "2026-12-04", ""} {
		both = append(both, idOf(t, e.ok(mkTask("Both "+due, "--due", due, "--tag", "ent-north", "--tag", "urgent")...)))
	}
	one := idOf(t, e.ok(mkTask("One", "--tag", "ent-north", "--due", "2026-12-03")...))
	plain := idOf(t, e.ok(mkTask("Untagged in the tagged deal", "--deal", deal, "--due", "2026-12-03")...))
	sams := idOf(t, e.ok("task", "create", "--title", "Sam's", "--assignee", samHuman, "--tag", "ent-north"))
	e.ok("person", "update", elenaID, "--name", "Elena R")
	org := idOf(t, e.ok("organization", "create", "--name", "Tagged Co", "--tag", "ent-north"))

	out := e.ok("daily", "--tag", "ent-north")
	wantSection(t, out, "deals", deal)
	if !slices.Contains(section(t, out, "today"), plain) {
		t.Errorf("today lacks the task that inherits the tag from its deal")
	}
	wantChanged(t, out, append([]string{deal, one, plain}, both...)...)
	if f := obj(t, out, "filters"); len(f["tag"].([]any)) != 1 {
		t.Errorf("filters %v", f)
	}
	out = e.ok("daily", "--tag", "ent-north", "--tag", "urgent")
	wantSection(t, out, "overdue", both[0])
	wantSection(t, out, "today", both[1])
	wantSection(t, out, "this_week", both[2])
	wantSection(t, out, "undated", both[3])
	wantSection(t, out, "deals")
	wantChanged(t, out, both...)
	wantChanged(t, e.ok("daily", "--any-tag", "urgent", "--any-tag", "nothing"), both...)
	// The team's changes also hold the shared records with the tag; a
	// human's day leaves them out, as it does without tags.
	wantChanged(t, e.ok("daily", "--team", "--tag", "ent-north"), append([]string{deal, one, plain, sams, org}, both...)...)
	e.refused("INVALID_VALUE", 2, "daily", "--tag", "Not A Tag")
}

// readCounter counts the listings of each prefix.
type readCounter struct {
	storage.Connector
	lists map[string]int
}

func (c *readCounter) List(prefix string) ([]string, error) {
	c.lists[prefix]++
	return c.Connector.List(prefix)
}

func TestDailyReadsEachTypeOnce(t *testing.T) {
	e := dailyWorld(t)
	e.ok(mkTask("Call")...)
	lists := map[string]int{}
	e.Wrap = func(c storage.Connector) storage.Connector { return &readCounter{c, lists} }
	before := e.Files()
	e.ok("daily", "--tag", "x")
	if !maps.Equal(before, e.Files()) {
		t.Error("daily wrote something")
	}
	if lists["records/tasks/"] == 0 {
		t.Fatalf("listings %v", lists)
	}
	for p, n := range lists {
		if n > 1 {
			t.Errorf("%s listed %d times", p, n)
		}
	}
}

func TestDailyOnATerminalIsATablePerSection(t *testing.T) {
	e := dailyWorld(t)
	e.ok(mkTask("Call Elena today", "--due", "2026-12-03")...)
	e.ok(mkDeal("--slug", "mine", "--manager", acmeHuman)...)
	e.TTY = true
	r := e.run("daily")
	at := -1
	for _, s := range []string{"OVERDUE (0)", "TODAY (1)", "Call Elena today", "THIS WEEK (0)", "UNDATED (0)", "DEALS (1 of 1)", "dl_mine", "CHANGES (", "filters"} {
		i := strings.Index(r.Stdout, s)
		if i <= at {
			t.Errorf("%q is missing or out of order in:\n%s", s, r.Stdout)
		}
		at = i
	}
}
