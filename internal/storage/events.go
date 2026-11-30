package storage

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"go.jetify.com/typeid"
)

// EventsDir is the folder of the change log.
const EventsDir = "events/"

// Event operations.
const (
	EventCreate = "create"
	EventUpdate = "update"
	EventDelete = "delete"
	// EventRepair closes a gap of a record's chain, from a version the log
	// leaves to the one it lacks: it records no write.
	EventRepair = "repair"
)

// Event is one immutable entry of the change log: who wrote which record,
// when, from which version to which, and the names of the fields that
// changed, never their values. A delete goes to version 0.
type Event struct {
	At            time.Time `json:"at"`
	Actor         string    `json:"actor"`
	Op            string    `json:"op"`
	Type          string    `json:"type"`
	ID            string    `json:"id"`
	Holder        string    `json:"holder,omitempty"`
	VersionBefore int       `json:"version_before"`
	VersionAfter  int       `json:"version_after"`
	Fields        []string  `json:"fields,omitempty"`
	// Path is where the event is stored; it is not part of the file.
	Path string `json:"-"`
}

// TextField is the name an event gives a change of the sidecar's text.
const TextField = "text"

// eventStamp is the instant at the start of an event's file name: no colon,
// so it is a valid path everywhere.
const eventStamp = "20060102T150405Z"

// EventDay is the folder of the events of one UTC day.
func EventDay(t time.Time) string { return EventsDir + t.UTC().Format("2006/01/02") + "/" }

// MissedEvent is an event the store could not write after its record was
// written: the record stays, and the command warns.
type MissedEvent struct {
	ID    string
	Path  string
	Error error
}

// MissedEvents returns the events this store failed to write.
func (s *Store) MissedEvents() []MissedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.missed)
}

// record writes the event of a write that succeeded. A failure is kept for
// MissedEvents and never undoes the write.
func (s *Store) record(op, actor string, at time.Time, before, after Record) {
	ev := Event{At: at, Actor: actor, Op: op}
	cur := after
	if cur == nil {
		cur = before
	}
	ev.ID = cur.Meta().ID
	if s.TypeOf != nil {
		ev.Type = s.TypeOf(ev.ID)
	}
	if before != nil {
		ev.VersionBefore = before.Meta().Version
	}
	if after != nil {
		ev.VersionAfter = after.Meta().Version
	}
	ev.Holder = holderOf(cur)
	if op != EventDelete {
		ev.Fields = changedFields(before, after)
	}
	if path, err := s.WriteEvent(ev); err != nil {
		s.mu.Lock()
		s.missed = append(s.missed, MissedEvent{ID: ev.ID, Path: path, Error: err})
		s.mu.Unlock()
	}
}

// WriteEvent writes ev, Path left out, as a new file of the change log and
// returns its path.
func (s *Store) WriteEvent(ev Event) (path string, err error) {
	tid, err := typeid.WithPrefix("ev")
	if err != nil {
		return "", err
	}
	path = EventDay(ev.At) + ev.At.UTC().Format(eventStamp) + "-" + tid.String() + ".json"
	data, err := json.MarshalIndent(ev, "", "  ")
	if err != nil {
		return path, err
	}
	_, err = s.c.Create(path, append(data, '\n'))
	return path, err
}

// holderOf is the record's holder field, "" for the types that have none.
func holderOf(rec Record) string {
	fields, _ := Fields(rec)
	for _, f := range fields {
		if f.Name == "holder" {
			var h string
			_ = json.Unmarshal(f.Value, &h)
			return h
		}
	}
	return ""
}

// changedFields lists the names of the fields whose stored value differs
// between before (nil: a create) and after, metadata left out, in the disk
// order of after, then those before had and after lost; a changed sidecar
// is TextField.
func changedFields(before, after Record) []string {
	values := func(rec Record) map[string]string {
		out := map[string]string{}
		if rec == nil {
			return out
		}
		fields, _ := Fields(rec)
		for _, f := range fields {
			out[f.Name] = string(f.Value)
		}
		return out
	}
	old, cur := values(before), values(after)
	var names []string
	add := func(n string) {
		if n != "id" && !slices.Contains(metaKeys, n) && !slices.Contains(names, n) && old[n] != cur[n] {
			names = append(names, n)
		}
	}
	afterFields, _ := Fields(after)
	for _, f := range afterFields {
		add(f.Name)
	}
	if before != nil {
		beforeFields, _ := Fields(before)
		for _, f := range beforeFields {
			if _, ok := cur[f.Name]; !ok {
				add(f.Name)
			}
		}
	}
	// An update reads no sidecar, so a text it writes counts as changed,
	// as it does for the new version.
	if t := after.Meta().Text; t != nil && (before != nil || *t != "") {
		names = append(names, TextField)
	}
	return names
}

// ErrMalformed marks an event file that is not a valid event.
var ErrMalformed = errors.New("not a valid event")

// EventAt is the instant an event's file name starts with, read from its
// path alone; ok is false for a name of another form.
func EventAt(path string) (at time.Time, ok bool) {
	name := path[strings.LastIndex(path, "/")+1:]
	if len(name) < len(eventStamp) {
		return time.Time{}, false
	}
	at, err := time.Parse(eventStamp, name[:len(eventStamp)])
	return at, err == nil
}

// Events reads the events of the given folders, each a prefix under
// EventsDir, sorted by at and then by name. keep, when set, picks the files
// to read by their path, before any is fetched. An event that cannot be read
// or decoded is returned in bad, with its error (ErrMalformed when it does
// not decode), so a caller can report it and go on.
func (s *Store) Events(prefixes []string, keep func(path string) bool) (events []Event, bad []Object, err error) {
	var paths []string
	for _, p := range prefixes {
		got, err := s.jsonPaths(p, keep)
		if err != nil {
			return nil, nil, err
		}
		paths = append(paths, got...)
	}
	slices.Sort(paths) // the name starts with the instant: name order is time order
	for _, o := range s.GetMany(paths) {
		if errors.Is(o.Err, ErrNotFound) {
			continue
		}
		ev := Event{Path: o.Path}
		if o.Err == nil {
			if err := json.Unmarshal(o.Data, &ev); err != nil || ev.ID == "" {
				o.Err = fail("decode", o.Path, errors.Join(ErrMalformed, err))
			}
		}
		if o.Err != nil {
			bad = append(bad, o)
			continue
		}
		events = append(events, ev)
	}
	return events, bad, nil
}
