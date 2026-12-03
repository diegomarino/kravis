package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/diegomarino/kravis/internal/storage"
)

// ChangeFilter limits a list by when and by whom its records were created
// and last updated. Every list takes it; its parts combine with AND, and the
// users of one part with OR.
type ChangeFilter struct {
	// UpdatedSince and UpdatedBefore bound updated_at, CreatedSince
	// created_at: instants as parseInstant reads them, "" for none.
	UpdatedSince, UpdatedBefore, CreatedSince string
	// UpdatedBy and CreatedBy are user IDs: the record's last author, or its
	// creator, must be one of them.
	UpdatedBy, CreatedBy []string
}

// instantHint shows the forms an instant takes.
const instantHint = "use an RFC 3339 time such as 2026-11-30T08:30:00+01:00 (without the offset it is in the workspace timezone), " +
	"a date such as 2026-11-30 (midnight in the workspace timezone), or a duration back from now such as 12h or 7d"

// relativeInstant is a duration back from now, in hours or days.
var relativeInstant = regexp.MustCompile(`^([0-9]{1,5})([hd])$`)

// parseInstant reads an instant for flag: RFC 3339, the same without its
// offset or seconds (in the workspace timezone), a date (its midnight there)
// or a number of hours or days (24 hours) back from now. It is in UTC, to
// the second.
func (ws *Workspace) parseInstant(flag, s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if m := relativeInstant.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		unit := time.Hour
		if m[2] == "d" {
			unit = 24 * time.Hour
		}
		return ws.clock().Add(-time.Duration(n) * unit).UTC().Truncate(time.Second), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	loc, err := ws.location()
	if err != nil {
		return time.Time{}, err
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", dateLayout} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, invalidValue(flag, instantHint, "%q is not an instant", s).with("value", s)
}

// changeKeep turns a ChangeFilter into a test of a record's metadata. given
// holds the filters as the caller wrote them, for the cursor's fingerprint,
// so a relative instant keeps continuing the same list; shown holds them as
// instants, for the list to echo.
func (ws *Workspace) changeKeep(f ChangeFilter) (keep func(*storage.Base) bool, given, shown map[string]any, err error) {
	bounds := []struct {
		flag, name, raw string
		at              time.Time
	}{
		{flag: "updated-since", name: "updated_since", raw: f.UpdatedSince},
		{flag: "updated-before", name: "updated_before", raw: f.UpdatedBefore},
		{flag: "created-since", name: "created_since", raw: f.CreatedSince},
	}
	given, shown = map[string]any{}, map[string]any{}
	for i, b := range bounds {
		if strings.TrimSpace(b.raw) == "" {
			continue
		}
		if bounds[i].at, err = ws.parseInstant(b.flag, b.raw); err != nil {
			return nil, nil, nil, err
		}
		given[b.name], shown[b.name] = strings.TrimSpace(b.raw), bounds[i].at.Format(time.RFC3339Nano)
	}
	for name, ids := range map[string][]string{"updated_by": f.UpdatedBy, "created_by": f.CreatedBy} {
		if len(ids) > 0 {
			given[name], shown[name] = ids, ids
		}
	}
	updatedSince, updatedBefore, createdSince := bounds[0].at, bounds[1].at, bounds[2].at
	keep = func(m *storage.Base) bool {
		return (updatedSince.IsZero() || !m.UpdatedAt.Before(updatedSince)) &&
			(updatedBefore.IsZero() || m.UpdatedAt.Before(updatedBefore)) &&
			(createdSince.IsZero() || !m.CreatedAt.Before(createdSince)) &&
			(len(f.UpdatedBy) == 0 || slices.Contains(f.UpdatedBy, m.UpdatedBy)) &&
			(len(f.CreatedBy) == 0 || slices.Contains(f.CreatedBy, m.CreatedBy))
	}
	return keep, given, shown, nil
}

// ChangeTypes are the record types kravis changes reads.
var ChangeTypes = []string{"user", "person", "organization", "interaction", "task", "deal", "project", "note"}

// ChangesOptions are what kravis changes takes.
type ChangesOptions struct {
	// Since is the instant from which a record's updated_at counts.
	Since string
	// By are user IDs: only records whose last author is one of them.
	By []string
	// Types narrows the read to these types; none reads them all.
	Types []string
	// Holder limits work records to one holder's; "" is no limit.
	Holder string
	// only, when set, narrows the records further: kravis daily's.
	only func(*storage.Base) bool
	// Page holds the limit and the cursor.
	Page ListOptions
}

// changedKind lists the records of one type that keep lets through, as
// rows of kravis changes. title is the record's title or name.
func changedKind[T any, P interface {
	*T
	storage.Record
}](ws *Workspace, k *kind[T, P], holder string, keep func(*storage.Base) bool, title func(P) (string, error)) ([]hit, error) {
	rows, err := k.scan(ws)
	if err != nil {
		return nil, err
	}
	var out []hit
	for _, r := range rows {
		m := r.rec.Meta()
		if (holder != "" && k.holder != nil && k.holder(r.rec) != holder) || !keep(m) {
			continue
		}
		t, err := title(r.rec)
		if err != nil {
			return nil, err
		}
		raw := func(x any) json.RawMessage { b, _ := json.Marshal(x); return b }
		updated := m.UpdatedAt.UTC()
		out = append(out, hit{key: updated.Format("2006-01-02T15:04:05.000000000"), id: r.id, view: View{
			{Name: "type", Value: raw(k.Name)}, {Name: "id", Value: raw(r.id)}, {Name: "version", Value: raw(m.Version)},
			{Name: "updated_at", Value: raw(updated)}, {Name: "updated_by", Value: raw(m.UpdatedBy)}, {Name: "title", Value: raw(t)},
		}})
	}
	return out, nil
}

// Changes lists the records of every type, or of the given ones, updated
// since an instant, live or not, oldest update first (docs/cli.md, Changes).
// Each row is the record as it is now: updated_by is only its last author.
func (ws *Workspace) Changes(o ChangesOptions) (*ListResult, error) {
	if strings.TrimSpace(o.Since) == "" {
		return nil, invalidValue("since", instantHint, "kravis changes needs --since")
	}
	for _, t := range o.Types {
		if !slices.Contains(ChangeTypes, t) {
			return nil, InvalidFlag("type", ChangeTypes, "%q is not a record type", t)
		}
	}
	if err := checkPage(o.Page); err != nil {
		return nil, err
	}
	if _, err := ws.parseInstant("since", o.Since); err != nil {
		return nil, err // named after its own flag, not a list's --updated-since
	}
	keep, given, shown, err := ws.changeKeep(ChangeFilter{UpdatedSince: o.Since, UpdatedBy: o.By})
	if err != nil {
		return nil, err
	}
	if o.only != nil {
		updated := keep
		keep = func(m *storage.Base) bool { return updated(m) && o.only(m) }
	}
	echo := func(m map[string]any) map[string]any {
		out := applied("holder", o.Holder, "since", m["updated_since"], "by", m["updated_by"])
		if len(o.Types) > 0 {
			out["type"] = o.Types
		}
		return out
	}
	raw, _ := json.Marshal(echo(given)) // map keys are sorted
	sum := sha256.Sum256([]byte("changes|" + string(raw)))
	fp := hex.EncodeToString(sum[:6])
	from, err := decodeCursor(o.Page.Cursor, fp)
	if err != nil {
		return nil, err
	}

	sources := map[string]func() ([]hit, error){
		"user": func() ([]hit, error) {
			return changedKind(ws, users, o.Holder, keep, func(u *User) (string, error) { return u.Name, nil })
		},
		"person": func() ([]hit, error) {
			return changedKind(ws, people, o.Holder, keep, func(p *Person) (string, error) { return p.Name, nil })
		},
		"organization": func() ([]hit, error) {
			return changedKind(ws, organizations, o.Holder, keep, func(g *Organization) (string, error) { return g.Name, nil })
		},
		"interaction": func() ([]hit, error) {
			return changedKind(ws, interactions, o.Holder, keep, func(i *Interaction) (string, error) { return i.Subject, nil })
		},
		"task": func() ([]hit, error) {
			return changedKind(ws, tasks, o.Holder, keep, func(t *Task) (string, error) { return t.Title, nil })
		},
		"deal": func() ([]hit, error) {
			return changedKind(ws, deals, o.Holder, keep, func(d *Deal) (string, error) { return d.Name, nil })
		},
		"project": func() ([]hit, error) {
			return changedKind(ws, projects, o.Holder, keep, func(p *Project) (string, error) { return p.Name, nil })
		},
		"note": func() ([]hit, error) {
			return changedKind(ws, notes, o.Holder, keep, func(n *Note) (string, error) {
				text, err := ws.Store.Text(notes.Path(n.ID))
				return excerpt(text), err
			})
		},
	}
	var hits []hit
	for _, t := range ChangeTypes {
		if len(o.Types) > 0 && !slices.Contains(o.Types, t) {
			continue
		}
		found, err := sources[t]()
		if err != nil {
			return nil, err
		}
		hits = append(hits, found...)
	}
	// Oldest update first, the ID breaking ties.
	cmp := func(a, b hit) int {
		if c := strings.Compare(a.key, b.key); c != 0 {
			return c
		}
		return strings.Compare(a.id, b.id)
	}
	slices.SortFunc(hits, cmp)

	res := &ListResult{Data: []View{}, Total: len(hits), Filters: echo(shown)}
	start := 0
	if from != nil {
		start = len(hits)
		if i := slices.IndexFunc(hits, func(h hit) bool { return cmp(h, hit{key: from.Key, id: from.ID}) > 0 }); i >= 0 {
			start = i
		}
	}
	end := len(hits)
	if o.Page.Limit > 0 && o.Page.Limit < end-start {
		end = start + o.Page.Limit
		next := cursor{hits[end-1].key, hits[end-1].id, fp}.encode()
		res.NextCursor = &next
	}
	for _, h := range hits[start:end] {
		res.Data = append(res.Data, h.view)
	}
	return res, nil
}
