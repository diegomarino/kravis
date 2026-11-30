package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegomarino/kravis/internal/storage"
)

// series lists the due dates of a series' tasks, soonest first, and their
// statuses.
func series(t *testing.T, e *env, id string) (dues, statuses []string) {
	t.Helper()
	for _, r := range e.ok("task", "list", "--series", id, "--all", "--limit", "0")["data"].([]any) {
		m := r.(map[string]any)
		dues, statuses = append(dues, m["due"].(string)), append(statuses, m["status"].(string))
	}
	return dues, statuses
}

// closeNext closes the open task of a series and returns the series' due
// dates afterwards.
func closeNext(t *testing.T, e *env, id string) []string {
	t.Helper()
	list := e.ok("task", "list", "--series", id, "--limit", "0")["data"].([]any)
	if len(list) != 1 {
		t.Fatalf("series %s has %d live tasks, want 1", id, len(list))
	}
	e.ok("task", "status", list[0].(map[string]any)["id"].(string), "done")
	dues, _ := series(t, e, id)
	return dues
}

func TestWORK_AC_04_ASeriesFollowsItsRRule(t *testing.T) {
	// The last day of the month: Feb 28, or 29 in a leap year, then Mar 31.
	for _, c := range []struct{ start, feb string }{{"2027-01-31", "2027-02-28"}, {"2028-01-31", "2028-02-29"}} {
		e := world(t)
		id := idOf(t, e.ok(mkTask("Monthly closing", "--due", c.start, "--recurrence", "FREQ=MONTHLY;BYMONTHDAY=-1")...))
		got := data(t, e.ok("task", "get", id, "--full"))
		if got["recurrence"] != "FREQ=MONTHLY;BYMONTHDAY=-1" || got["series"] != id || got["series_start"] != c.start || got["next_due"] != c.feb {
			t.Errorf("stored %v", got)
		}
		closeNext(t, e, id)
		if dues := closeNext(t, e, id); !slices.Equal(dues, []string{c.start, c.feb, c.start[:5] + "03-31"}) {
			t.Errorf("BYMONTHDAY=-1: dues %v", dues)
		}
		if f := e.findings(); len(f) != 0 {
			t.Errorf("check: %v", f)
		}
	}
	e := world(t)
	// The 31st skips the months without one, as RFC 5545 says.
	id := idOf(t, e.ok(mkTask("On the 31st", "--due", "2027-01-31", "--recurrence", "FREQ=MONTHLY;BYMONTHDAY=31")...))
	if dues := closeNext(t, e, id); !slices.Equal(dues, []string{"2027-01-31", "2027-03-31"}) {
		t.Errorf("BYMONTHDAY=31: dues %v", dues)
	}
	// Two weekdays alternate. 2026-11-30 is a Monday.
	w := idOf(t, e.ok(mkTask("Standup", "--due", "2026-11-30", "--recurrence", "FREQ=WEEKLY;BYDAY=MO,TH")...))
	closeNext(t, e, w)
	closeNext(t, e, w)
	if dues := closeNext(t, e, w); !slices.Equal(dues, []string{"2026-11-30", "2026-12-03", "2026-12-07", "2026-12-10"}) {
		t.Errorf("BYDAY=MO,TH: dues %v", dues)
	}
}

// barrier holds the creation of a series key until two writers reach it,
// so both have looked for the successor before either writes it. Each
// writer keeps its own connector: wrap gives it one that waits here.
type barrier struct {
	mu      sync.Mutex
	waiting int
	release chan struct{}
}

func (b *barrier) arm() {
	b.mu.Lock()
	b.release = make(chan struct{})
	b.mu.Unlock()
}

func (b *barrier) wrap(c storage.Connector) storage.Connector { return &gated{Connector: c, b: b} }

type gated struct {
	storage.Connector
	b *barrier
}

func (g *gated) Create(p string, data []byte) (storage.Token, error) {
	b := g.b
	b.mu.Lock()
	ch := b.release
	if ch != nil && strings.HasPrefix(p, "keys/task-series/") {
		b.waiting++
		if b.waiting == 2 {
			close(ch)
			b.release = nil
		}
		b.mu.Unlock()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
		}
	} else {
		b.mu.Unlock()
	}
	return g.Connector.Create(p, data)
}

// Two closes of one task run at once, each with a connector of its own as
// two processes have, on a local folder (which locks its writes) and in a
// bucket.
func TestWORK_AC_05_TwoConcurrentClosesCreateOneSuccessor(t *testing.T) {
	for _, kind := range []string{"local", "s3"} {
		t.Run(kind, func(t *testing.T) {
			var e *env
			if kind == "local" {
				e = newEnv(t)
				t.Setenv("KRAVIS_WORKSPACE", e.Workspace)
			} else {
				e = newBucketEnv(t, "fake").env
			}
			b := &barrier{}
			e.Wrap = b.wrap
			e.mustInit()
			id := idOf(t, e.ok("task", "create", "--title", "Weekly report", "--assignee", userID, "--due", "2026-11-30", "--recurrence", "FREQ=WEEKLY"))
			b.arm()
			var wg sync.WaitGroup
			codes := make([]int, 2)
			for i := range codes {
				wg.Go(func() { codes[i] = e.run("task", "status", id, "done").Code })
			}
			wg.Wait()
			if b.waiting != 2 {
				t.Fatalf("%d writers reached the successor's key, want 2", b.waiting)
			}
			if codes[0] != 0 || codes[1] != 0 {
				t.Fatalf("exit codes %v", codes)
			}
			dues, statuses := series(t, e, id)
			if !slices.Equal(dues, []string{"2026-11-30", "2026-12-07"}) || !slices.Equal(statuses, []string{"done", "todo"}) {
				t.Errorf("series %v %v, want one successor", dues, statuses)
			}
			if f := e.findings(); len(f) != 0 {
				t.Errorf("check: %v", f)
			}
		})
	}
}

func TestWORK_AC_06_ASeriesWithACountEndsAtItsLastTask(t *testing.T) {
	e := world(t)
	id := idOf(t, e.ok(mkTask("Quarterly report", "--due", "2026-12-15", "--recurrence", "FREQ=MONTHLY;INTERVAL=3;COUNT=3")...))
	closeNext(t, e, id)
	// COUNT counts from the series' start, kept on every task: deleting the
	// first task does not lengthen the series.
	e.ok("task", "delete", id)
	if dues := closeNext(t, e, id); !slices.Equal(dues, []string{"2027-03-15", "2027-06-15"}) {
		t.Fatalf("dues %v", dues)
	}
	last := e.ok("task", "list", "--series", id)["data"].([]any)[0].(map[string]any)["id"].(string)
	if _, ok := data(t, e.ok("task", "get", last, "--full"))["next_due"]; ok {
		t.Error("the last task of the series shows a next_due")
	}
	e.ok("task", "status", last, "done")
	if dues, _ := series(t, e, id); len(dues) != 2 {
		t.Errorf("a task after the third: %v", dues)
	}
	// UNTIL ends a series the same way.
	u := idOf(t, e.ok(mkTask("Daily standup", "--due", "2026-12-01", "--recurrence", "FREQ=DAILY;UNTIL=20261202")...))
	closeNext(t, e, u)
	e.ok("task", "status", e.ok("task", "list", "--series", u)["data"].([]any)[0].(map[string]any)["id"].(string), "canceled")
	if dues, _ := series(t, e, u); !slices.Equal(dues, []string{"2026-12-01", "2026-12-02"}) {
		t.Errorf("UNTIL: dues %v", dues)
	}
}

// The rule runs in the workspace timezone: in Europe/Madrid the 2nd starts
// at 23:00 UTC on the 1st, so an UNTIL of the 1st at 23:30 UTC includes it.
// The day after a change of summer time keeps its date too.
func TestRecurrenceRunsInTheWorkspaceTimezone(t *testing.T) {
	e := world(t)
	u := idOf(t, e.ok(mkTask("Until in UTC", "--due", "2026-12-01", "--recurrence", "FREQ=DAILY;UNTIL=20261201T233000Z")...))
	if nd := data(t, e.ok("task", "get", u, "--fields", "next_due"))["next_due"]; nd != "2026-12-02" {
		t.Errorf("next_due %v, want 2026-12-02 in Europe/Madrid", nd)
	}
	d := idOf(t, e.ok(mkTask("Across summer time", "--due", "2027-03-27", "--recurrence", "FREQ=DAILY")...))
	if dues := closeNext(t, e, d); !slices.Equal(dues, []string{"2027-03-27", "2027-03-28"}) {
		t.Errorf("dues %v", dues)
	}
	if dues := closeNext(t, e, d); dues[2] != "2027-03-29" {
		t.Errorf("dues %v", dues)
	}
}

func TestWORK_AC_07_ClosingLateDoesNotShiftTheSeries(t *testing.T) {
	e := world(t)
	e.Now = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC) // two weeks after the due date
	id := idOf(t, e.ok(mkTask("Weekly report", "--due", "2026-12-04", "--recurrence", "FREQ=WEEKLY;INTERVAL=2")...))
	dues := closeNext(t, e, id)
	if !slices.Equal(dues, []string{"2026-12-04", "2026-12-18"}) {
		t.Errorf("dues %v, want the next one counted from the due date", dues)
	}
}

// crashing fails the first replace of one path, as a process that dies
// between creating the successor and writing the close.
type crashing struct {
	storage.Connector
	path    string
	crashed bool
}

func (c *crashing) Replace(p string, data []byte, token storage.Token) (storage.Token, error) {
	if p == c.path && !c.crashed {
		c.crashed = true
		return "", errors.New("killed")
	}
	return c.Connector.Replace(p, data, token)
}

func TestWORK_AC_08_ACloseInterruptedAfterTheSuccessorCompletesWhenRepeated(t *testing.T) {
	e := newEnv(t)
	t.Setenv("KRAVIS_WORKSPACE", e.Workspace)
	c := &crashing{Connector: storage.NewLocal(e.Workspace)}
	e.Connector = c
	e.mustInit()
	id := idOf(t, e.ok("task", "create", "--title", "Monthly closing", "--assignee", userID, "--due", "2026-11-30", "--recurrence", "FREQ=MONTHLY"))
	c.path = taskFile(t, id)
	if r := e.run("task", "status", id, "done"); r.Code == 0 {
		t.Fatalf("the crash did not fail the close: %s", r.Stdout)
	}
	if dues, statuses := series(t, e, id); len(dues) != 2 || statuses[0] != "todo" {
		t.Fatalf("after the crash: %v %v, want the successor and the task still open", dues, statuses)
	}
	outcomeOf(t, e.ok("task", "status", id, "done"), "updated")
	dues, statuses := series(t, e, id)
	if !slices.Equal(dues, []string{"2026-11-30", "2026-12-30"}) || !slices.Equal(statuses, []string{"done", "todo"}) {
		t.Errorf("after the repeat: %v %v", dues, statuses)
	}
	// One create for the successor and one update for the close: the
	// interrupted close wrote no event.
	next := e.ok("task", "list", "--series", id)["data"].([]any)[0].(map[string]any)["id"].(string)
	if got := summary(eventsOf(t, c, next)); len(got) != 1 || !strings.HasPrefix(got[0], "create 0>1") {
		t.Errorf("successor events %v", got)
	}
	if got := summary(eventsOf(t, c, id)); len(got) != 2 || !strings.HasPrefix(got[1], "update 1>2") {
		t.Errorf("task events %v", got)
	}
	if f := e.findings(); len(f) != 0 {
		t.Errorf("check: %v", f)
	}
}

func TestWORK_INV_10_ARecurringTaskClosesOnlyWithItsSuccessor(t *testing.T) {
	e := taskWorld(t)
	id := idOf(t, e.ok("task", "create", "--title", "Monthly closing", "--assignee", evaID, "--agent", bot2ID,
		"--due", "2026-11-30", "--recurrence", "FREQ=MONTHLY;BYMONTHDAY=-1", "--tag", "closing", "--tag", "finance"))
	// The successor would be assigned to a human no longer live (an edit by
	// hand): the close is refused and the task stays open.
	path := "records/users/" + evaID + ".json"
	rec := readRecord(t, path)
	rec["live"] = false
	writeRecord(t, path, rec)
	e.refused("INVALID_VALUE", 2, "task", "status", id, "done")
	rec["live"] = true
	writeRecord(t, path, rec)
	// Canceling also continues the series, with the parent and people kept.
	e.ok("task", "update", id, "--assignee", acmeHuman, "--agent", acmeAgent)
	e.ok("task", "status", id, "canceled")
	next := e.ok("task", "list", "--series", id, "--full")["data"].([]any)[0].(map[string]any)
	if next["due"] != "2026-12-31" || next["assignee"] != acmeHuman || next["agent"] != acmeAgent || next["title"] != "Monthly closing" ||
		fmt.Sprint(next["tags"]) != "[closing finance]" {
		t.Errorf("successor %v", next)
	}
	// The change log has the successor's create and then the close.
	local := storage.NewLocal(e.Workspace)
	if got := summary(eventsOf(t, local, next["id"].(string))); len(got) != 1 || !strings.HasPrefix(got[0], "create 0>1") {
		t.Errorf("successor events %v", got)
	}
	if got := summary(eventsOf(t, local, id)); len(got) != 3 || !strings.HasPrefix(got[2], "update 2>3 status") {
		t.Errorf("task events %v", got)
	}
	// Reopening and closing again creates no second successor.
	e.ok("task", "status", id, "todo")
	e.ok("task", "status", id, "done")
	if dues, _ := series(t, e, id); len(dues) != 2 {
		t.Errorf("dues %v, want one successor", dues)
	}
	// Two tasks of a series cannot share a due date.
	e.refused("INVALID_VALUE", 2, "task", "update", next["id"].(string), "--due", "2026-11-30")
	// Ending the series: the last task closes with no successor.
	e.ok("task", "update", next["id"].(string), "--recurrence", "")
	e.ok("task", "status", next["id"].(string), "done")
	if dues, _ := series(t, e, id); len(dues) != 2 {
		t.Errorf("an ended series went on: %v", dues)
	}
	if f := e.findings(); len(f) != 0 {
		t.Errorf("check: %v", f)
	}
}

func TestRecurrenceIsValidated(t *testing.T) {
	e := world(t)
	for _, rule := range []string{"FREQ=FORTNIGHTLY", "COUNT=2", "FREQ=DAILY;COUNT=2;UNTIL=20261209", "FREQ=WEEKLY;BYDAY=XX",
		"FREQ=MONTHLY;BYMONTHDAY=32", "DTSTART:20261201\nRRULE:FREQ=DAILY", "FREQ=YEARLY;BYEASTER=0", "freq=daily", "FREQ=DAILY;INTERVAL=0", "FREQ=DAILY;COUNT=0", "FREQ=DAILY;COUNT=-1"} {
		eo := e.refused("INVALID_VALUE", 2, mkTask("Bad rule", "--due", "2026-12-01", "--recurrence", rule)...)
		if h, _ := eo["hint"].(string); !strings.Contains(h, "FREQ=MONTHLY;BYMONTHDAY=-1") {
			t.Errorf("%s: hint %q", rule, h)
		}
	}
	e.refused("INVALID_VALUE", 2, mkTask("No due", "--recurrence", "FREQ=WEEKLY")...)
	id := idOf(t, e.ok(mkTask("Prefixed", "--due", "2026-12-01", "--recurrence", "RRULE:FREQ=YEARLY;UNTIL=20301231")...))
	e.refused("INVALID_VALUE", 2, "task", "update", id, "--due", "")
	if got := data(t, e.ok("task", "get", id, "--fields", "next_due,recurrence")); got["next_due"] != "2027-12-01" || got["recurrence"] != "FREQ=YEARLY;UNTIL=20301231" {
		t.Errorf("got %v", got)
	}
	// A task without a series starts one when it gets a rule.
	p := idOf(t, e.ok(mkTask("Plain", "--due", "2026-12-07")...))
	if got := data(t, e.ok("task", "update", p, "--recurrence", "FREQ=WEEKLY")); got["series"] != p || got["series_start"] != "2026-12-07" {
		t.Errorf("update: %v", got)
	}
	// A project closed with --cancel-tasks ends its series.
	e.ok("project", "create", "--name", "Audit")
	r := idOf(t, e.ok(mkTask("Audit step", "--project", "pr_audit", "--due", "2026-12-01", "--recurrence", "FREQ=WEEKLY")...))
	e.ok("project", "close", "pr_audit", "--cancel-tasks")
	if dues, _ := series(t, e, r); len(dues) != 1 {
		t.Errorf("closing the project continued the series: %v", dues)
	}
	if got := data(t, e.ok("task", "get", r, "--full")); got["recurrence"] != nil || got["next_due"] != nil {
		t.Errorf("a task canceled with its project keeps its rule: %v", got)
	}
}

// dying fails the first create of a task record and every write after it, as
// a process that dies after writing the task's keys and cleans up nothing.
type dying struct {
	storage.Connector
	armed, dead bool
}

func (c *dying) Create(p string, data []byte) (storage.Token, error) {
	if c.armed && strings.HasPrefix(p, "records/tasks/") {
		c.dead = true
	}
	if c.dead {
		return "", errors.New("killed")
	}
	return c.Connector.Create(p, data)
}

func (c *dying) Delete(p string, token storage.Token) error {
	if c.dead {
		return errors.New("killed")
	}
	return c.Connector.Delete(p, token)
}

// A recurring task from an interaction: repeating its create with another
// rule is a conflict, and a create interrupted after its origin key names the
// series after the ID the key holds.
func TestARecurringFollowUpDeduplicatesAndRecovers(t *testing.T) {
	e := newEnv(t)
	t.Setenv("KRAVIS_WORKSPACE", e.Workspace)
	c := &dying{Connector: storage.NewLocal(e.Workspace)}
	e.Connector = c
	e.mustInit()
	e.ok("person", "create", "--name", "Elena Ruiz")
	e.ok(record("Data room documentation")...)
	args := []string{"task", "create", "--title", "Monthly call", "--assignee", userID, "--interaction", dataRoomID,
		"--due", "2026-12-01", "--recurrence", "FREQ=MONTHLY"}
	c.armed = true
	if r := e.run(args...); r.Code == 0 {
		t.Fatalf("the interrupted create succeeded: %s", r.Stdout)
	}
	c.armed, c.dead = false, false
	got := data(t, e.ok(append(args, "--full")...))
	if got["series"] != got["id"] {
		t.Errorf("series %v, want the task's own ID %v", got["series"], got["id"])
	}
	e.refused("DEDUP_CONFLICT", 4, append(args[:len(args)-1], "FREQ=WEEKLY")...)
	if f := e.findings(); len(f) != 0 {
		t.Errorf("check: %v", f)
	}
}
