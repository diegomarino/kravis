package main

import (
	"fmt"
	"testing"
	"time"
)

// worldTime is the clock the worlds are built at.
var worldTime = time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)

func lastActivity(t *testing.T, list map[string]any) []string {
	t.Helper()
	var out []string
	for _, r := range list["data"].([]any) {
		out = append(out, fmt.Sprint(r.(map[string]any)["last_activity"]))
	}
	return out
}

func TestWORK_AC_03_AProjectListWithStaleShowsTheProjectsWithNoRecentActivity(t *testing.T) {
	e := projectWorld(t)
	e.ok(mkProject("--name", "Zeta")...) // at worldTime
	e.Now = worldTime.AddDate(0, 0, 1)
	e.ok(mkProject()...)
	e.Now = worldTime.AddDate(0, 0, 11)
	// Nothing touched for 10 days or more: both show, oldest activity first.
	out := e.ok("project", "list", "--stale", "7")
	if got := ids(t, out); fmt.Sprint(got) != "[pr_zeta pr_data-room]" {
		t.Errorf("stale %v", got)
	}
	if got := lastActivity(t, out); fmt.Sprint(got) != "[2026-11-24T09:30:00Z 2026-11-25T09:30:00Z]" {
		t.Errorf("last_activity %v", got)
	}
	if f := obj(t, out, "filters"); f["stale"] != float64(7) || f["live"] != true {
		t.Errorf("filters %v", f)
	}
	// A task touched yesterday keeps its project out, though the project
	// itself did not change.
	e.Now = worldTime.AddDate(0, 0, 10)
	e.ok(mkTask("Upload the deck", "--project", "pr_zeta")...)
	e.Now = worldTime.AddDate(0, 0, 11)
	if got := ids(t, e.ok("project", "list", "--stale", "7")); fmt.Sprint(got) != "[pr_data-room]" {
		t.Errorf("with a recent task %v", got)
	}
	// It combines with AND with the other filters, and a closed project is
	// never stale.
	if got := ids(t, e.ok("project", "list", "--stale", "7", "--deal", sierraDeal)); len(got) != 0 {
		t.Errorf("with --deal %v", got)
	}
	e.ok("project", "close", "pr_data-room")
	if got := ids(t, e.ok("project", "list", "--stale", "7", "--all")); len(got) != 0 {
		t.Errorf("closed %v", got)
	}
	e.refused("INVALID_VALUE", 2, "project", "list", "--stale", "0")
}

func TestDEALS_AC_02_ADealListWithStaleShowsTheDealsWithNoRecentActivity(t *testing.T) {
	e := projectWorld(t)
	e.Now = worldTime.AddDate(0, 0, 10)
	out := e.ok("deal", "list", "--stale", "7")
	if got := ids(t, out); fmt.Sprint(got) != "["+sierraDeal+"]" {
		t.Errorf("stale %v", got)
	}
	if got := lastActivity(t, out); fmt.Sprint(got) != "[2026-11-24T09:30:00Z]" {
		t.Errorf("last_activity %v", got)
	}
	// An interaction touched yesterday keeps the deal out.
	e.Now = worldTime.AddDate(0, 0, 9)
	e.ok(record("Call about the offer", "--deal", sierraDeal)...)
	e.Now = worldTime.AddDate(0, 0, 10)
	if got := ids(t, e.ok("deal", "list", "--stale", "7")); len(got) != 0 {
		t.Errorf("with a recent interaction %v", got)
	}
}

func TestDEALS_AC_02_ATaskOnAProjectOfTheDealIsActivityOfTheDeal(t *testing.T) {
	e := projectWorld(t)
	e.ok(mkProject("--deal", sierraDeal)...)
	e.Now = worldTime.AddDate(0, 0, 9)
	e.ok(mkTask("Upload the deck", "--project", "pr_data-room")...)
	e.Now = worldTime.AddDate(0, 0, 10)
	if got := ids(t, e.ok("deal", "list", "--stale", "7")); len(got) != 0 {
		t.Errorf("with a recent task on its project %v", got)
	}
}
