package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diegomarino/kravis/internal/storage"
)

// repaired runs kravis log repair on id and returns the steps it wrote.
func repaired(t *testing.T, e *env, id string) []string {
	t.Helper()
	var steps []string
	for _, v := range e.ok("log", "repair", id)["data"].([]any) {
		ev := v.(map[string]any)
		if at, _ := time.Parse(time.RFC3339, ev["at"].(string)); ev["op"] != storage.EventRepair || ev["id"] != id || ev["actor"] != userID ||
			at.IsZero() || ev["at"] != at.UTC().Format(time.RFC3339) {
			t.Errorf("repair event %v", ev)
		}
		steps = append(steps, summary([]storage.Event{{Op: "repair", VersionBefore: int(ev["version_before"].(float64)), VersionAfter: int(ev["version_after"].(float64))}})...)
	}
	return steps
}

// cleanCheck fails unless kravis check returns [] with exit code 0.
func cleanCheck(t *testing.T, e *env, what string) {
	t.Helper()
	if r := e.run("check"); r.Code != 0 || len(r.JSON(t)["data"].([]any)) != 0 {
		t.Fatalf("%s: check exits %d with %s", what, r.Code, r.Stdout)
	}
}

// A lost event leaves an EVENT_MISSING that kravis log repair closes, for a
// record that is still there and for one deleted since.
func TestWORKSPACE_AC_26_LogRepairClosesAnEventGap(t *testing.T) {
	e := newEnv(t)
	e.mustInit()
	local := storage.NewLocal(e.Workspace)
	task := func(title string) string {
		id := data(t, e.ok("task", "create", "--assignee", userID, "--title", title))["id"].(string)
		e.ok("task", "update", id, "--title", title+" today")
		e.ok("task", "update", id, "--title", title+" now")
		return id
	}

	// A gap in the middle: 1>2 is lost, 2>3 stays.
	id := task("Send the teaser")
	removeEvent(t, e, id, 1)
	if r := e.run("check"); r.Code != 6 || len(e.findings()["EVENT_MISSING"]) != 1 {
		t.Fatalf("a lost event: check exits %d with %s", r.Code, r.Stdout)
	}
	if got := repaired(t, e, id); !slices.Equal(got, []string{"repair 1>2 "}) {
		t.Errorf("repair: %q", got)
	}
	cleanCheck(t, e, "after the repair")
	if got := repaired(t, e, id); len(got) != 0 {
		t.Errorf("a second repair: %q", got)
	}

	// The last update is lost, then the task is deleted with Kravis.
	id = task("Book the room")
	removeEvent(t, e, id, 2)
	e.ok("task", "delete", id)
	if f := e.findings()["EVENT_MISSING"]; len(f) != 1 {
		t.Fatalf("a deleted task with a gap: %v", f)
	}
	if got := repaired(t, e, id); !slices.Equal(got, []string{"repair 2>3 "}) {
		t.Errorf("repair of a deleted task: %q", got)
	}
	cleanCheck(t, e, "after the repair of a deleted task")

	// A record removed by hand, and one restored from a backup.
	id = task("Call the printer")
	must(t, os.Remove(taskFile(t, id)))
	if got := repaired(t, e, id); !slices.Equal(got, []string{"repair 3>0 "}) {
		t.Errorf("repair of a removed task: %q", got)
	}
	id = task("Order the cards")
	path := taskFile(t, id)
	backup, err := os.ReadFile(path)
	must(t, err)
	e.ok("task", "update", id, "--title", "Order the cards later")
	must(t, os.WriteFile(path, backup, 0o600))
	if got := repaired(t, e, id); !slices.Equal(got, []string{"repair 4>3 "}) {
		t.Errorf("repair of a restored task: %q", got)
	}

	// A lost create of a record created since the log began.
	pe := data(t, e.ok("person", "create", "--name", "Elena Ruiz"))["id"].(string)
	removeEvent(t, e, pe, 0)
	if got := repaired(t, e, pe); !slices.Equal(got, []string{"repair 0>1 "}) {
		t.Errorf("repair of a lost create: %q", got)
	}
	cleanCheck(t, e, "after every repair")
	if evs := eventsOf(t, local, pe); len(evs) != 1 || evs[0].Type != "person" || evs[0].Holder != "" {
		t.Errorf("person repair: %+v", evs)
	}

	e.refused("NOT_FOUND", 3, "log", "repair", "tk_none")
}

// A work record's log is repaired only by an actor of its holder: for
// another holder's actor the record does not exist, as for every write.
func TestLogRepairOfAnotherHoldersRecordIsNotFound(t *testing.T) {
	e := newEnv(t)
	e.mustInit()
	e.ok("organization", "create", "--name", "Schrute Farms", "--own", "--domain", "schrute-farms.example")
	e.ok("user", "create", "dwight", "--human", "--holder", "org_schrute-farms")
	id := data(t, e.ok("--actor", "us_dwight", "task", "create", "--assignee", "us_dwight", "--title", "Harvest the beets"))["id"].(string)
	e.ok("--actor", "us_dwight", "task", "update", id, "--title", "Harvest the beets today")
	removeEvent(t, e, id, 1)

	e.refused("NOT_FOUND", 3, "log", "repair", id)
	if len(e.findings()["EVENT_MISSING"]) != 1 {
		t.Fatal("the refused repair wrote an event")
	}
	e.ok("--actor", "us_dwight", "log", "repair", id)
	cleanCheck(t, e, "after the holder's own repair")
}

// A write that lands while log repair reads, after it listed the events, is
// no gap to repair: repair refuses with VERSION_CONFLICT and writes nothing,
// and the writer's own event keeps the chain whole.
func TestLogRepairRefusesARecordThatChangesWhileItReads(t *testing.T) {
	e := newEnv(t)
	t.Setenv("KRAVIS_WORKSPACE", e.Workspace)
	mem := storage.NewMemory()
	e.Connector = mem
	e.mustInit()
	id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "t-0"))["id"].(string)
	listed, done := false, false
	mem.Hook = func(op storage.Op, p string) error {
		switch {
		case done:
		case op == storage.OpList && p == storage.EventsDir:
			listed = true
		case listed && op == storage.OpGet && strings.Contains(p, id) && !strings.HasPrefix(p, storage.EventsDir):
			done = true // the events are listed: write before the record is read
			e.ok("task", "update", id, "--title", "t-1")
		}
		return nil
	}
	e.refused("VERSION_CONFLICT", 4, "log", "repair", id)
	if !done {
		t.Fatal("the write never ran")
	}
	if got := summary(eventsOf(t, mem, id)); len(got) != 2 {
		t.Errorf("events: %q", got)
	}
	cleanCheck(t, e, "after a refused repair")
}
