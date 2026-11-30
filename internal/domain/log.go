package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	"github.com/diegomarino/kravis/internal/storage"
)

// LogOptions are what kravis log takes.
type LogOptions struct {
	// Since and Until bound an event's at, as parseInstant reads them: at
	// or after Since, before Until. "" is no bound.
	Since, Until string
	// By, Types and IDs keep the events by one of these actors, of one of
	// these types, about one of these records; none keeps every one.
	By, Types, IDs []string
	// Holder keeps the events of one holder's records.
	Holder string
	// Visible limits the log to the actor's holder and the records every
	// holder shares; "" is no limit.
	Visible string
	// Listed, when set, is told each folder the log lists.
	Listed func(prefix string)
	Page   ListOptions
}

// Log returns one page of the change log, oldest first. With --since it
// lists only the day folders from that day on, up to --until or today.
func (ws *Workspace) Log(o LogOptions) (*ListResult, error) {
	if err := checkPage(o.Page); err != nil {
		return nil, err
	}
	for _, t := range o.Types {
		if typeByName(t).Name == "" {
			return nil, InvalidFlag("type", typeNames(), "%q is not a record type", t)
		}
	}
	var since, until time.Time
	var err error
	if o.Since != "" {
		if since, err = ws.parseInstant("since", o.Since); err != nil {
			return nil, err
		}
	}
	if o.Until != "" {
		if until, err = ws.parseInstant("until", o.Until); err != nil {
			return nil, err
		}
	}
	// The holder shown is the one asked for, else the actor's limit.
	shown := applied("holder", firstOf(o.Holder, o.Visible), "visible_to", o.Visible, "by", nilIfNone(o.By), "type", nilIfNone(o.Types), "id", nilIfNone(o.IDs))
	given := applied("since", o.Since, "until", o.Until)
	for k, v := range shown {
		given[k] = v
	}
	if !since.IsZero() {
		shown["since"] = since.Format(time.RFC3339)
	}
	if !until.IsZero() {
		shown["until"] = until.Format(time.RFC3339)
	}
	delete(shown, "visible_to")   // only for the cursor
	raw, _ := json.Marshal(given) // map keys are sorted
	sum := sha256.Sum256(append([]byte("log|"), raw...))
	fp := hex.EncodeToString(sum[:6])
	from, err := decodeCursor(o.Page.Cursor, fp)
	if err != nil {
		return nil, err
	}

	prefixes := eventPrefixes(since, until, ws.clock())
	if o.Listed != nil {
		for _, p := range prefixes {
			o.Listed(p)
		}
	}
	// The instant starts each file name: the range picks the files to read
	// before any is fetched.
	inRange := func(p string) bool {
		at, ok := storage.EventAt(p)
		return !ok || ((since.IsZero() || !at.Before(since.Truncate(time.Second))) && (until.IsZero() || at.Before(until)))
	}
	events, bad, err := ws.Store.Events(prefixes, inRange)
	if err != nil {
		return nil, err
	}
	if len(bad) > 0 {
		return nil, newError(CodeStorageUnavailable, "run kravis check, which lists every event it cannot read",
			"%v", bad[0].Err).with("event", bad[0].Path)
	}
	in := func(list []string, v string) bool { return len(list) == 0 || slices.Contains(list, v) }
	events = slices.DeleteFunc(events, func(ev storage.Event) bool {
		return (!since.IsZero() && ev.At.Before(since)) || (!until.IsZero() && !ev.At.Before(until)) ||
			!in(o.By, ev.Actor) || !in(o.Types, ev.Type) || !in(o.IDs, ev.ID) ||
			(o.Holder != "" && ev.Holder != o.Holder) ||
			(o.Visible != "" && !sharedEvent(ev) && ev.Holder != o.Visible)
	})
	// Events are sorted by path, which starts with the day and the instant.
	res := &ListResult{Data: []View{}, Total: len(events), Filters: shown}
	start := 0
	if from != nil {
		start = len(events)
		if i := slices.IndexFunc(events, func(ev storage.Event) bool { return ev.Path > from.ID }); i >= 0 {
			start = i
		}
	}
	end := len(events)
	if o.Page.Limit > 0 && o.Page.Limit < end-start {
		end = start + o.Page.Limit
		next := cursor{ID: events[end-1].Path, Fingerprint: fp}.encode()
		res.NextCursor = &next
	}
	for _, ev := range events[start:end] {
		res.Data = append(res.Data, eventView(ev))
	}
	return res, nil
}

// Ranges up to maxDays days are listed day by day, up to maxMonths months
// month by month, and longer ones, like no --since, in one listing of every
// event: each listing is one request at least, on a bucket.
const (
	maxDays   = 31
	maxMonths = 12
)

// eventPrefixes are the folders a log from since to until lists. Without
// until it reaches one day past now, for a writer whose clock runs ahead.
func eventPrefixes(since, until, now time.Time) []string {
	if since.IsZero() {
		return []string{storage.EventsDir}
	}
	last := until
	if last.IsZero() {
		last = now.Add(24 * time.Hour)
	}
	since, last = since.UTC(), last.UTC()
	var out []string
	switch {
	case last.Sub(since) <= maxDays*24*time.Hour:
		for d := since.Truncate(24 * time.Hour); !d.After(last); d = d.AddDate(0, 0, 1) {
			out = append(out, storage.EventDay(d))
		}
	case last.Sub(since) <= maxMonths*31*24*time.Hour:
		for m := time.Date(since.Year(), since.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(last); m = m.AddDate(0, 1, 0) {
			out = append(out, storage.EventsDir+m.Format("2006/01")+"/")
		}
	default:
		out = []string{storage.EventsDir}
	}
	return out
}

// eventView is an event as the log shows it: the fields of its file, in
// their order.
func eventView(ev storage.Event) View {
	raw, _ := json.Marshal(ev)
	var fields []storage.Field
	dec := json.NewDecoder(bytes.NewReader(raw))
	_, _ = dec.Token()
	for dec.More() {
		k, _ := dec.Token()
		var v json.RawMessage
		_ = dec.Decode(&v)
		fields = append(fields, storage.Field{Name: k.(string), Value: v})
	}
	return View(fields)
}

// sharedEvent is an event about a record every holder reads: a person, an
// organization or a user, as a read limited to a holder still shows them.
func sharedEvent(ev storage.Event) bool { return ev.Holder == "" || ev.Type == users.Name }

func nilIfNone(s []string) any {
	if len(s) == 0 {
		return nil
	}
	return s
}

func typeByName(name string) Type {
	for _, t := range Types() {
		if t.Name == name {
			return t
		}
	}
	return Type{}
}

func typeNames() []string {
	var out []string
	for _, t := range Types() {
		out = append(out, t.Name)
	}
	return out
}
