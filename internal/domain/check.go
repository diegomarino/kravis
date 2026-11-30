package domain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/diegomarino/kravis/internal/storage"
)

// Finding codes of `kravis check`.
const (
	FindingFileMissing      = "WORKSPACE_FILE_MISSING"
	FindingFileInvalid      = "WORKSPACE_FILE_INVALID"
	FindingOrphanSidecar    = "ORPHAN_SIDECAR"
	FindingUnreadableRecord = "UNREADABLE_RECORD"
	FindingMalformedRecord  = "MALFORMED_RECORD"
	FindingInvalidRecord    = "INVALID_RECORD"
	FindingKeyWithoutValue  = "KEY_WITHOUT_VALUE"
	FindingValueWithoutKey  = "VALUE_WITHOUT_KEY"
	FindingHolderMismatch   = "HOLDER_MISMATCH"
	FindingEventMissing     = "EVENT_MISSING"
)

// audits check the records of each type against its rules and its natural
// keys against the values they stand for, then what they refer to. Each
// type that refers to others adds its audit here, as it adds itself to
// referenceScans.
var audits = []func(st *storage.Store, add addFinding) error{
	people.audit, organizations.audit, users.audit, interactions.audit, tasks.audit, deals.audit, projects.audit, notes.audit,
	auditUserLinks, auditPersonLinks, auditInteractionLinks, auditTaskLinks, auditDealLinks, auditProjectLinks, auditNoteLinks,
}

type addFinding func(code, record, format string, args ...any)

// Finding is one thing `check` found wrong. Record is the path of the file
// it concerns, relative to the workspace.
type Finding struct {
	Code    string `json:"code"`
	Record  string `json:"record"`
	Message string `json:"message"`
}

// anyRecord decodes any record far enough to see that it is one.
type anyRecord struct{ storage.Base }

// Check validates the workspace on c and returns what it finds, an empty
// (never nil) list for a clean workspace. It never writes. An error is a
// failure to look, not a finding.
func Check(c storage.Connector) ([]Finding, error) {
	findings := []Finding{}
	add := func(code, record, format string, args ...any) {
		findings = append(findings, Finding{code, record, fmt.Sprintf(format, args...)})
	}
	files := []struct {
		path string
		read func() error
	}{
		{MarkerPath, func() error { return readFile(c, MarkerPath, new(Marker)) }},
		{ConfigPath, func() error { return readFile(c, ConfigPath, new(Config)) }},
	}
	for _, f := range files {
		switch err := f.read(); {
		case err == nil:
		case errors.Is(err, storage.ErrNotFound):
			add(FindingFileMissing, f.path, "%s does not exist", f.path)
		case errors.Is(err, storage.ErrUnavailable):
			return nil, err
		default:
			add(FindingFileInvalid, f.path, "%v", err)
		}
	}

	st := storage.NewStore(c, nil)
	paths, err := c.List("records/")
	if err != nil {
		return nil, err
	}
	recs := map[string]storage.Base{} // the records read, by ID
	jsons := st.GetMany(slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return !strings.HasSuffix(p, ".json") }))
	for _, p := range paths {
		switch {
		case strings.HasSuffix(p, ".json"):
			o := jsons[0]
			jsons = jsons[1:]
			data, err := o.Data, o.Err
			if errors.Is(err, storage.ErrNotFound) {
				continue // removed while we looked
			}
			if err != nil {
				add(FindingUnreadableRecord, p, "%v", err)
				continue
			}
			var rec anyRecord
			if err := storage.Decode(data, &rec); err != nil {
				add(FindingMalformedRecord, p, "not a valid record: %v", err)
			} else if rec.ID == "" {
				add(FindingMalformedRecord, p, "the record has no id")
			} else {
				recs[rec.ID] = rec.Base
			}
		case strings.HasSuffix(p, ".md"):
			if json := strings.TrimSuffix(p, ".md") + ".json"; !slices.Contains(paths, json) {
				add(FindingOrphanSidecar, p, "the sidecar has no JSON record next to it")
			}
		}
	}
	for _, audit := range audits {
		if err := audit(st, add); err != nil {
			return nil, err
		}
	}
	if err := auditEvents(st, paths, recs, add); err != nil {
		return nil, err
	}
	return findings, nil
}

// auditEvents checks each record's version chain in the change log: from
// its first event, each event must start at the version the previous one
// left, and the last must leave the record's current version (0 once
// deleted). A record created before the change log began (before its oldest
// event) may have no events, or a first event above version 0: that is no
// gap. A record created since must have its create.
//
// A record that is there but cannot be read, or whose version is not a
// positive number, is reported as such, and its chain is not walked. An
// event file that cannot be read or decoded is reported too.
//
// Other writers may write while check reads, so a gap found in the first
// read is read again, the record and the log, and only one that is still
// there is reported.
func auditEvents(st *storage.Store, paths []string, recs map[string]storage.Base, add addFinding) error {
	events, bad, err := st.Events([]string{storage.EventsDir}, nil)
	if err != nil {
		return err
	}
	for _, o := range bad {
		if errors.Is(o.Err, storage.ErrMalformed) {
			add(FindingMalformedRecord, o.Path, "not a valid event: %v", o.Err)
		} else {
			add(FindingUnreadableRecord, o.Path, "%v", o.Err)
		}
	}
	gaps := chainGaps(events, paths, recs, nil)
	if len(gaps) == 0 {
		return nil
	}
	if events, _, err = st.Events([]string{storage.EventsDir}, nil); err != nil {
		return err
	}
	for _, id := range gaps {
		var rec anyRecord
		data, _, err := st.Raw(pathOf(id))
		switch {
		case errors.Is(err, storage.ErrNotFound):
			delete(recs, id)
		case err != nil:
			// Not at the path its ID gives (a record misplaced by hand,
			// which check reports): keep what the first read saw.
		case storage.Decode(data, &rec) == nil && rec.ID == id:
			recs[id] = rec.Base
		}
	}
	for _, id := range chainGaps(events, paths, recs, gaps) {
		add(FindingEventMissing, pathOf(id), "the change log of %s has a gap: its events do not lead, one version after another, from its creation or its first event to the current version %d", id, recs[id].Version)
	}
	return nil
}

// chainGaps returns the IDs whose chain has a gap, among only (nil: every
// record and every ID in the log), in a stable order. A chain is whole when
// every version is entered as often as it is left, except the start, left
// once more, and the current version, entered once more (both even when
// they are the same version). Concurrent writers and writes within one
// millisecond can store events out of order, so the order is not used.
func chainGaps(events []storage.Event, paths []string, recs map[string]storage.Base, only []string) []string {
	byID := map[string][]storage.Event{}
	var ids []string
	var start time.Time // the oldest event: when the log began
	for _, ev := range events {
		if _, ok := byID[ev.ID]; !ok {
			ids = append(ids, ev.ID)
		}
		byID[ev.ID] = append(byID[ev.ID], ev)
		if start.IsZero() || ev.At.Before(start) {
			start = ev.At
		}
	}
	for _, id := range slices.Sorted(maps.Keys(recs)) {
		if _, ok := byID[id]; !ok {
			ids = append(ids, id)
		}
	}
	var gaps []string
	for _, id := range ids {
		if only != nil && !slices.Contains(only, id) {
			continue
		}
		chain := byID[id]
		rec, exists := recs[id]
		if (!exists && slices.Contains(paths, pathOf(id))) || (exists && rec.Version < 1) {
			continue // reported as unreadable or invalid
		}
		// Created since the log began: the chain must hold the create.
		since := exists && !start.IsZero() && !rec.CreatedAt.IsZero() && !rec.CreatedAt.Before(start)
		if len(chain) == 0 {
			if since {
				gaps = append(gaps, id)
			}
			continue
		}
		want := rec.Version
		balance := map[int]int{} // left minus entered, by version
		touched, created := false, false
		for _, ev := range chain {
			balance[ev.VersionBefore]++
			balance[ev.VersionAfter]--
			touched = touched || ev.VersionBefore == want || ev.VersionAfter == want
			created = created || ev.VersionBefore == 0
		}
		balance[want]++ // the current version closes the chain...
		starts := 0
		for _, b := range balance {
			switch {
			case b == 1:
				starts++ // ...and the start opens it
			case b != 0:
				starts = 2
			}
		}
		if starts > 1 || !touched || (since && !created) {
			gaps = append(gaps, id)
		}
	}
	return gaps
}

// chainRepairs returns the steps, from one version to another, that close
// the gaps of one record's chain (see chainGaps), oldest first; none for a
// whole chain. With the current version want counted as left once more, as
// chainGaps counts it, the chain falls into pieces: each ends at a version
// entered more often than left, and the next starts at one left more often
// than entered, the current version last. Each end, in the order of time,
// leads to the next start but the first, which is where the chain begins:
// version 0 when the record was created, or since the log began (since).
func chainRepairs(chain []storage.Event, want int, since bool) [][2]int {
	type mark struct {
		v  int
		at time.Time
	}
	balance := map[int]int{want: 1}
	left, entered := map[int]time.Time{}, map[int]time.Time{} // first left, last entered
	var last time.Time
	created := false
	for _, ev := range chain {
		balance[ev.VersionBefore]++
		balance[ev.VersionAfter]--
		if t, ok := left[ev.VersionBefore]; !ok || ev.At.Before(t) {
			left[ev.VersionBefore] = ev.At
		}
		if !ev.At.Before(entered[ev.VersionAfter]) {
			entered[ev.VersionAfter] = ev.At
		}
		if ev.At.After(last) {
			last = ev.At
		}
		created = created || ev.VersionBefore == 0
	}
	var starts, ends []mark
	if since && !created {
		ends = append(ends, mark{0, time.Time{}}) // the lost create
	}
	for _, v := range slices.Sorted(maps.Keys(balance)) {
		for b := balance[v]; b > 0; b-- {
			at := left[v]
			if v == want && b == 1 {
				at = last.Add(time.Nanosecond) // the current version: after every event
			}
			starts = append(starts, mark{v, at})
		}
		for b := balance[v]; b < 0; b++ {
			ends = append(ends, mark{v, entered[v]})
		}
	}
	byTime := func(a, b mark) int { return a.at.Compare(b.at) }
	slices.SortStableFunc(starts, byTime)
	slices.SortStableFunc(ends, byTime)
	if len(starts) > len(ends) {
		// The beginning: the create, else the oldest start.
		i := slices.IndexFunc(starts, func(m mark) bool { return m.v == 0 && created })
		starts = slices.Delete(starts, max(i, 0), max(i, 0)+1)
	}
	var out [][2]int
	for i := range min(len(starts), len(ends)) {
		out = append(out, [2]int{ends[i].v, starts[i].v})
	}
	return out
}
