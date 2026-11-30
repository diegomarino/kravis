package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegomarino/kravis/internal/storage"
)

// eventsOf reads every event of the workspace on c that is about id, in
// order of at.
func eventsOf(t *testing.T, c storage.Connector, id string) []storage.Event {
	t.Helper()
	all, bad, err := storage.NewStore(c, nil).Events([]string{storage.EventsDir}, nil)
	if err != nil || len(bad) > 0 {
		t.Fatal(err, bad)
	}
	return slices.DeleteFunc(all, func(ev storage.Event) bool { return ev.ID != id })
}

func summary(evs []storage.Event) []string {
	var out []string
	for _, ev := range evs {
		out = append(out, fmt.Sprintf("%s %d>%d %s", ev.Op, ev.VersionBefore, ev.VersionAfter, strings.Join(ev.Fields, ",")))
	}
	return out
}

func TestWORKSPACE_INV_16_EveryWriteLeavesOneEvent(t *testing.T) {
	e := newEnv(t)
	e.mustInit()
	local := storage.NewLocal(e.Workspace)
	id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "Send the teaser"))["id"].(string)
	e.ok("task", "update", id, "--title", "Send the teaser today")
	e.ok("task", "update", id, "--title", "Send the teaser today") // unchanged: no event
	e.ok("task", "update", id, "--add-tag", "teaser")
	e.ok("task", "status", id, "done")
	e.ok("task", "delete", id)

	evs := eventsOf(t, local, id)
	want := []string{
		"create 0>1 holder,title,status,category,live,assignee",
		"update 1>2 title",
		"update 2>3 tags",
		"update 3>4 status,category,live",
		"delete 4>0 ",
	}
	// Writes within one second share at, so compare as sets.
	if got := slices.Sorted(slices.Values(summary(evs))); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		t.Errorf("events\ngot  %q\nwant %q", got, want)
	}
	for _, ev := range evs {
		if ev.Actor != userID || ev.Type != "task" || ev.Holder != orgID || ev.At.IsZero() {
			t.Errorf("event %+v", ev)
		}
		if day := storage.EventDay(ev.At); !strings.HasPrefix(ev.Path, day) {
			t.Errorf("%s is not in %s", ev.Path, day)
		}
	}

	// A person has no holder, and its event none either.
	pe := data(t, e.ok("person", "create", "--name", "Elena Ruiz"))["id"].(string)
	if evs := eventsOf(t, local, pe); len(evs) != 1 || evs[0].Holder != "" || evs[0].Type != "person" {
		t.Errorf("person events: %+v", evs)
	}
	if f := e.findings(); len(f) != 0 {
		t.Errorf("check: %v", f)
	}
}

func TestWORKSPACE_INV_17_CheckWalksTheVersionChain(t *testing.T) {
	e := newEnv(t)
	e.Now = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	e.mustInit()
	local := storage.NewLocal(e.Workspace)
	id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "t-0"))["id"].(string)
	e.ok("task", "update", id, "--title", "t-1")
	// Written before the change log began: there was no log then.
	must(t, os.RemoveAll(filepath.Join(e.Workspace, "events")))
	if f := e.findings(); len(f) != 0 {
		t.Fatalf("a record older than the log, with no events: %v", f)
	}
	e.Now = time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)
	for i := range 3 {
		e.ok("task", "update", id, "--title", fmt.Sprintf("t-%d", i+2))
	}
	if f := e.findings(); len(f) != 0 {
		t.Fatalf("a record older than the log, from version 2: %v", f)
	}
	// A gap after the first event is one: 2>3 stays, 3>4 goes.
	removeEvent(t, e, id, 3)
	got := e.findings()["EVENT_MISSING"]
	if len(got) != 1 || !strings.Contains(got[0], taskFile(t, id)) {
		t.Fatalf("a gap: %v (events %q)", got, summary(eventsOf(t, local, id)))
	}

	// A record created since the log began must have its create, even with
	// no other event, or with later ones only.
	pe := data(t, e.ok("person", "create", "--name", "Elena Ruiz"))["id"].(string)
	removeEvent(t, e, pe, 0)
	if got := e.findings()["EVENT_MISSING"]; len(got) != 2 || !strings.Contains(strings.Join(got, " "), pe) {
		t.Fatalf("a lost create: %v", got)
	}
	e.ok("person", "update", pe, "--name", "Elena Ruiz Mora")
	if got := e.findings()["EVENT_MISSING"]; len(got) != 2 {
		t.Fatalf("a lost create, then an update: %v", got)
	}

	// An event file that is not an event is reported, and check goes on.
	writeFile(t, e, "events/2026/11/24/20261124T093000Z-ev_broken.json", "{ not json")
	f := e.findings()
	if len(f["MALFORMED_RECORD"]) != 1 || !strings.Contains(f["MALFORMED_RECORD"][0], "ev_broken") || len(f["EVENT_MISSING"]) != 2 {
		t.Fatalf("a broken event: %v", f)
	}
	e.refused("STORAGE_UNAVAILABLE", 5, "log")
}

// A write made while check reads is no gap: check reads the record and the
// log again before it reports one.
func TestCheckRereadsAGapBeforeReportingIt(t *testing.T) {
	e := newEnv(t)
	t.Setenv("KRAVIS_WORKSPACE", e.Workspace)
	mem := storage.NewMemory()
	e.Connector = mem
	e.mustInit()
	id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "t-0"))["id"].(string)
	done := false
	mem.Hook = func(op storage.Op, p string) error {
		if op == storage.OpList && p == storage.EventsDir && !done {
			done = true // the records are read: write before the log is
			e.ok("task", "update", id, "--title", "t-1")
			e.ok("person", "create", "--name", "Elena Ruiz")
		}
		return nil
	}
	if f := e.findings(); len(f) != 0 || !done {
		t.Fatalf("check during writes: %v (hooked %v)", f, done)
	}
}

func TestWORKSPACE_AC_20_ConcurrentWritersLeaveEveryEvent(t *testing.T) {
	for _, kind := range []string{"local", "fake"} {
		t.Run(kind, func(t *testing.T) {
			var e *bucketEnv
			var conn func() storage.Connector
			if kind == "local" {
				e = &bucketEnv{env: newEnv(t)}
				conn = func() storage.Connector { return storage.NewLocal(e.Workspace) }
			} else {
				e = newBucketEnv(t, kind)
				conn = e.conn
			}
			e.mustInit()
			id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "t-0"))["id"].(string)
			var wg sync.WaitGroup
			for _, field := range []string{"title", "due"} {
				wg.Go(func() {
					for i := range 50 {
						v := fmt.Sprintf("t-%d", i+1)
						if field == "due" {
							v = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format(time.DateOnly)
						}
						e.retrying("task", "update", id, "--"+field, v)
					}
				})
			}
			wg.Wait()
			evs := eventsOf(t, conn(), id)
			updates, last := 0, 0
			for _, ev := range evs {
				if ev.Op == storage.EventUpdate {
					updates++
				}
				last = max(last, ev.VersionAfter)
			}
			version := data(t, e.ok("task", "get", id, "--full"))["version"]
			if updates != 100 || version != 101.0 || last != 101 {
				t.Fatalf("%d update events, last version %d, task version %v; want 100, 101, 101", updates, last, version)
			}
			if f := e.findings(); len(f) != 0 {
				t.Errorf("check: %v", f)
			}
		})
	}
}

// noEvents fails every event write, as an outage that starts right after
// the record's write would.
type noEvents struct{ storage.Connector }

func (c noEvents) Create(p string, data []byte) (storage.Token, error) {
	if strings.HasPrefix(p, storage.EventsDir) {
		return "", fmt.Errorf("injected: %w", storage.ErrUnavailable)
	}
	return c.Connector.Create(p, data)
}

func TestWORKSPACE_AC_21_AnEventNotWrittenWarnsAndCheckReportsIt(t *testing.T) {
	e := newEnv(t)
	e.mustInit()
	id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "t-0"))["id"].(string)

	e.Connector = noEvents{storage.NewLocal(e.Workspace)}
	out := e.ok("task", "update", id, "--title", "t-1")
	if data(t, out)["title"] != "t-1" {
		t.Fatalf("the record was not written: %v", out)
	}
	ws, _ := out["warnings"].([]any)
	if len(ws) != 1 || ws[0].(map[string]any)["code"] != "EVENT_NOT_WRITTEN" || obj(t, ws[0], "details")["id"] != id {
		t.Fatalf("warnings: %v", out["warnings"])
	}

	e.Connector = nil
	e.ok("task", "update", id, "--title", "t-2")
	if got := e.findings()["EVENT_MISSING"]; len(got) != 1 || !strings.Contains(got[0], id) {
		t.Fatalf("check: %v", e.findings())
	}
}

// logOf runs kravis log with args and returns its events as "actor op id".
func (e *env) logOf(args ...string) []string {
	e.t.Helper()
	var out []string
	for _, v := range e.ok(append([]string{"log", "--limit", "0"}, args...)...)["data"].([]any) {
		ev := v.(map[string]any)
		out = append(out, fmt.Sprintf("%s %s %s %v", ev["actor"], ev["op"], ev["id"], ev["fields"]))
	}
	return out
}

func TestWORKSPACE_AC_19_LogByShowsWhoChangedWhat(t *testing.T) {
	e := taskWorld(t)
	id := data(t, e.ok(mkTask("Send the teaser")...))["id"].(string)
	e.ok(as(acmeHuman, "task", "update", id, "--title", "Send the teaser today")...)
	e.ok(as(evaID, "task", "update", id, "--due", "2026-11-28")...)

	got := e.logOf("--by", acmeHuman, "--id", id)
	want := []string{
		acmeHuman + " create " + id + " [holder title status category live assignee]",
		acmeHuman + " update " + id + " [title]",
	}
	if !slices.Equal(slices.Sorted(slices.Values(got)), want) {
		t.Errorf("log --by %s\ngot  %q\nwant %q", acmeHuman, got, want)
	}
	if got := e.logOf("--by", evaID, "--type", "task"); len(got) != 1 || got[0] != evaID+" update "+id+" [due]" {
		t.Errorf("log --by %s: %q", evaID, got)
	}

	// Pages follow the order of at, and a cursor continues the same log.
	first := e.ok("log", "--id", id, "--limit", "2")
	next, _ := first["next_cursor"].(string)
	if first["total"] != 3.0 || next == "" {
		t.Fatalf("first page: %v", first)
	}
	if rest := e.ok("log", "--id", id, "--limit", "2", "--cursor", next); len(rest["data"].([]any)) != 1 || rest["next_cursor"] != nil {
		t.Errorf("second page: %v", rest)
	}
	e.refused("INVALID_VALUE", 2, "log", "--id", "other", "--limit", "2", "--cursor", next)
	e.refused("INVALID_VALUE", 2, "log", "--type", "wizard")
	e.refused("INVALID_VALUE", 2, "log", "--since", "yesterday")
}

// counting counts the prefixes listed through it.
type counting struct {
	storage.Connector
	mu     sync.Mutex
	listed []string
}

func (c *counting) List(prefix string) ([]string, error) {
	c.mu.Lock()
	c.listed = append(c.listed, prefix)
	c.mu.Unlock()
	return c.Connector.List(prefix)
}

func TestWORKSPACE_AC_22_LogSinceReadsOnlyTheDaysItNeeds(t *testing.T) {
	e := newEnv(t)
	e.Now = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	e.mustInit()
	e.ok("task", "create", "--assignee", userID, "--title", "Old")
	e.Now = time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)
	e.ok("task", "create", "--assignee", userID, "--title", "New")

	c := &counting{Connector: storage.NewLocal(e.Workspace)}
	e.Connector = c
	r := e.run("log", "--since", "1d", "--verbose")
	if r.Code != 0 {
		t.Fatalf("code %d: %s", r.Code, r.Stderr)
	}
	var events []string
	for _, v := range r.JSON(t)["data"].([]any) {
		events = append(events, v.(map[string]any)["op"].(string))
	}
	if !slices.Equal(events, []string{"create"}) {
		t.Errorf("events since 1d: %v", events)
	}
	var days []string
	for _, p := range c.listed {
		if strings.HasPrefix(p, storage.EventsDir) {
			days = append(days, p)
		}
	}
	// From the day of --since to the day after today, for a writer whose
	// clock runs ahead.
	want := []string{"events/2026/11/23/", "events/2026/11/24/", "events/2026/11/25/"}
	if !slices.Equal(days, want) {
		t.Errorf("listed %v, want %v", days, want)
	}
	for _, d := range want {
		if !strings.Contains(r.Stderr, "prefix="+d) {
			t.Errorf("--verbose does not log %s: %s", d, r.Stderr)
		}
	}
	if strings.Contains(r.Stderr, "events/2026/11/20/") {
		t.Errorf("--verbose logs an earlier day: %s", r.Stderr)
	}
}

func TestWORKSPACE_INV_18_LogIsLimitedToTheActorsHolder(t *testing.T) {
	e := world(t)
	mine := data(t, e.ok(as(acmeHuman, "task", "create", "--assignee", acmeHuman, "--title", "Mine")...))["id"].(string)
	theirs := data(t, e.ok(as(otherHuman, "task", "create", "--assignee", otherHuman, "--title", "Theirs")...))["id"].(string)

	ids := func(args ...string) []string {
		var out []string
		for _, v := range e.ok(append([]string{"log", "--limit", "0"}, args...)...)["data"].([]any) {
			out = append(out, v.(map[string]any)["id"].(string))
		}
		return out
	}
	got := ids(as(acmeHuman)...)
	if !slices.Contains(got, mine) || slices.Contains(got, theirs) || !slices.Contains(got, elenaID) || !slices.Contains(got, otherHuman) {
		t.Errorf("an actor's log: %v", got)
	}
	if got := ids(as(acmeHuman, "--all-holders")...); !slices.Contains(got, theirs) {
		t.Errorf("--all-holders: %v", got)
	}
	if got := ids(as(acmeHuman, "--all-holders", "--holder", otherOrg, "--type", "task")...); !slices.Equal(got, []string{theirs}) {
		t.Errorf("--holder: %v", got)
	}
	if f := e.ok(as(acmeHuman, "log")...)["filters"].(map[string]any); f["holder"] != orgID {
		t.Errorf("filters: %v", f)
	}
}

// initRace fails the first event write, and answers the first create of
// kravis.json as if another init had written it, so init runs a second pass.
type initRace struct {
	storage.Connector
	event, marker bool
}

func (c *initRace) Create(p string, data []byte) (storage.Token, error) {
	switch {
	case !c.event && strings.HasPrefix(p, storage.EventsDir):
		c.event = true
		return "", fmt.Errorf("injected: %w", storage.ErrUnavailable)
	case !c.marker && p == "kravis.json":
		c.marker = true
		return "", fmt.Errorf("injected: %w", storage.ErrExists)
	}
	return c.Connector.Create(p, data)
}

// An event that a first pass of init missed is still reported when a later
// pass completes the workspace.
func TestInitReportsEventsMissedInAnEarlierPass(t *testing.T) {
	e := newEnv(t)
	c := &initRace{Connector: storage.NewLocal(e.Workspace)}
	e.Connector = c
	r := e.init()
	if r.Code != 0 || !c.event || !c.marker {
		t.Fatalf("init: code %d, stderr %q, injected %v %v", r.Code, r.Stderr, c.event, c.marker)
	}
	ws, _ := r.JSON(t)["warnings"].([]any)
	if len(ws) != 1 || ws[0].(map[string]any)["code"] != "EVENT_NOT_WRITTEN" {
		t.Fatalf("warnings: %v", r.Stdout)
	}
}
