package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// madrid is an instant of 30 November 2026 in the workspace timezone
// (Europe/Madrid, UTC+1 then).
func madrid(hour int) time.Time { return time.Date(2026, 11, 30, hour-1, 0, 0, 0, time.UTC) }

// threeTasks creates tasks updated at 08:00, 12:00 and 19:00 in the
// workspace timezone, and returns their IDs.
func threeTasks(e *env) []string {
	e.t.Helper()
	var out []string
	for _, h := range []int{8, 12, 19} {
		e.Now = madrid(h)
		out = append(out, idOf(e.t, e.ok(mkTask("Call Elena")...)))
	}
	return out
}

func TestWORKSPACE_AC_15_UpdatedSinceKeepsTheRecordsUpdatedAtOrAfterTheInstant(t *testing.T) {
	e := world(t)
	tk := threeTasks(e)
	e.Now = madrid(20)
	out := e.ok("task", "list", "--updated-since", "2026-11-30T09:00")
	if got := ids(t, out); !slices.Equal(got, tk[1:]) {
		t.Errorf("updated since 09:00: %v, want %v", got, tk[1:])
	}
	if f := obj(t, out, "filters"); f["updated_since"] != "2026-11-30T08:00:00Z" {
		t.Errorf("filters %v", f)
	}
	for _, tt := range []struct {
		args []string
		want []string
	}{
		{[]string{"--updated-since", "2026-11-30T12:00:00+01:00"}, tk[1:]},
		{[]string{"--updated-since", "2026-11-30"}, tk},
		{[]string{"--updated-since", "2026-12-01"}, nil},
		{[]string{"--updated-since", "10h"}, tk[1:]},
		{[]string{"--updated-since", "1d"}, tk},
		{[]string{"--updated-before", "2026-11-30T12:00"}, tk[:1]},
		{[]string{"--updated-since", "9h", "--updated-before", "2h"}, tk[1:2]},
		{[]string{"--created-since", "2026-11-30T19:00"}, tk[2:]},
	} {
		if got := ids(t, e.ok(append([]string{"task", "list"}, tt.args...)...)); !slices.Equal(got, tt.want) {
			t.Errorf("%v: %v, want %v", tt.args, got, tt.want)
		}
	}
	// A fractional instant is echoed as it was applied.
	if f := obj(t, e.ok("task", "list", "--updated-since", "2026-11-30T09:00:00.5+01:00"), "filters"); f["updated_since"] != "2026-11-30T08:00:00.5Z" {
		t.Errorf("fractional filters %v", f)
	}
	// A relative instant keeps continuing the same list a while later.
	page := e.ok("task", "list", "--updated-since", "1d", "--limit", "1")
	e.Now = e.Now.Add(time.Minute)
	if got := ids(t, e.ok("task", "list", "--updated-since", "1d", "--limit", "1", "--cursor", page["next_cursor"].(string))); !slices.Equal(got, tk[1:2]) {
		t.Errorf("second page %v", got)
	}
	// The filters combine with AND with the list's own ones.
	if got := ids(t, e.ok("task", "list", "--updated-since", "2026-11-30T09:00", "--assignee", otherHuman)); len(got) != 0 {
		t.Errorf("AND with --assignee: %v", got)
	}
}

func TestWORKSPACE_AC_16_UpdatedByLeavesOutRecordsLastChangedByAnother(t *testing.T) {
	e := world(t)
	tk := threeTasks(e)
	e.ok(as(acmeAgent, "task", "update", tk[0], "--title", "Call Elena again")...)
	if got := ids(t, e.ok("task", "list", "--updated-by", acmeHuman)); !slices.Equal(got, tk[1:]) {
		t.Errorf("updated by %s: %v, want %v", acmeHuman, got, tk[1:])
	}
	if got := ids(t, e.ok("task", "list", "--updated-by", acmeAgent)); !slices.Equal(got, tk[:1]) {
		t.Errorf("updated by %s: %v", acmeAgent, got)
	}
	if got := ids(t, e.ok("task", "list", "--updated-by", acmeAgent, "--updated-by", acmeHuman)); len(got) != 3 {
		t.Errorf("OR within --updated-by: %v", got)
	}
	// The creator stays the creator; updated_by is only the last author.
	if got := ids(t, e.ok("task", "list", "--created-by", acmeHuman, "--created-by", otherHuman)); len(got) != 3 {
		t.Errorf("created by %s: %v", acmeHuman, got)
	}
	if got := ids(t, e.ok("task", "list", "--created-by", acmeAgent)); len(got) != 0 {
		t.Errorf("created by %s: %v", acmeAgent, got)
	}
	f := obj(t, e.ok("person", "list", "--updated-by", acmeHuman), "filters")
	if by, _ := f["updated_by"].([]any); len(by) != 1 || by[0] != acmeHuman {
		t.Errorf("filters %v", f)
	}
}

func TestWORKSPACE_AC_17_ChangesMixesTypesOldestUpdateFirst(t *testing.T) {
	e := world(t) // everything so far was written at the default clock, 24 November
	tk := threeTasks(e)
	e.Now = madrid(9)
	e.ok("person", "update", elenaID, "--name", "Elena Ruiz Vidal")
	e.Now = madrid(21)
	out := e.ok("changes", "--since", "1d")
	var got [][2]string
	for _, r := range out["data"].([]any) {
		row := r.(map[string]any)
		got = append(got, [2]string{row["type"].(string), row["id"].(string)})
		for _, k := range []string{"type", "id", "version", "updated_at", "updated_by", "title"} {
			if _, ok := row[k]; !ok {
				t.Errorf("row %v lacks %s", row, k)
			}
		}
	}
	want := [][2]string{{"task", tk[0]}, {"person", elenaID}, {"task", tk[1]}, {"task", tk[2]}}
	if !slices.Equal(got, want) {
		t.Errorf("changes: %v, want %v", got, want)
	}
	if out["total"] != float64(4) {
		t.Errorf("total %v", out["total"])
	}
	if got := ids(t, e.ok("changes", "--since", "1d", "--type", "person")); !slices.Equal(got, []string{elenaID}) {
		t.Errorf("--type person: %v", got)
	}
	if got := ids(t, e.ok("changes", "--since", "1d", "--by", otherHuman)); len(got) != 0 {
		t.Errorf("--by %s: %v", otherHuman, got)
	}
	// Another holder's tasks are left out unless --all-holders.
	e.Now = madrid(21)
	other := idOf(t, e.ok(as(otherHuman, "task", "create", "--title", "Other's call", "--assignee", otherHuman)...))
	if got := ids(t, e.ok("changes", "--since", "1d")); slices.Contains(got, other) {
		t.Errorf("another holder's task shown: %v", got)
	}
	if got := ids(t, e.ok("changes", "--since", "1d", "--all-holders")); !slices.Contains(got, other) {
		t.Errorf("--all-holders: %v", got)
	}
	// Paging follows the list conventions.
	page := e.ok("changes", "--since", "1d", "--limit", "2")
	next := e.ok("changes", "--since", "1d", "--limit", "2", "--cursor", page["next_cursor"].(string))
	if got := ids(t, next); !slices.Equal(got, []string{tk[1], tk[2]}) || next["next_cursor"] != nil {
		t.Errorf("second page %v", next)
	}
}

func TestWORKSPACE_AC_18_AMalformedInstantIsInvalidValueWithTheFormats(t *testing.T) {
	e := world(t)
	for _, args := range [][]string{
		{"task", "list", "--updated-since", "30/11/2026"},
		{"note", "list", "--updated-before", "2026-11-31"},
		{"user", "list", "--created-since", "3w"},
		{"changes", "--since", "yesterday"},
		{"changes"},
	} {
		eo := e.refused("INVALID_VALUE", 2, args...)
		hint, _ := eo["hint"].(string)
		for _, form := range []string{"RFC 3339", "2026-11-30", "12h", "7d"} {
			if !strings.Contains(hint, form) {
				t.Errorf("%v: hint %q does not show %s", args, hint, form)
			}
		}
	}
	if d := obj(t, e.refused("INVALID_VALUE", 2, "changes", "--since", "tomorrow"), "details"); d["field"] != "since" {
		t.Errorf("changes details %v", d)
	}
	eo := e.refused("INVALID_VALUE", 2, "deal", "list", "--updated-since", "tomorrow")
	if d := obj(t, eo, "details"); d["field"] != "updated-since" || d["value"] != "tomorrow" {
		t.Errorf("details %v", d)
	}
}
