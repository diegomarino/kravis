package domain

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/diegomarino/kravis/internal/storage"
)

// DailyOptions are what kravis daily takes.
type DailyOptions struct {
	// Actor, if any, limits the read to its holder, and without User or
	// Team the day is theirs, or their handler's.
	Actor *User
	// User, when set, is the human whose day it is.
	User *string
	// Team is the day of the whole holder.
	Team bool
	// Since is the instant from which changes count.
	Since string
	// DealsLimit is the most deals to return; 0 returns them all.
	DealsLimit int
	Tags       TagFilter
}

// Daily is the day of a human or of a holder.
type Daily struct {
	Overdue  []View     `json:"overdue"`
	Today    []View     `json:"today"`
	ThisWeek []View     `json:"this_week"`
	Undated  []View     `json:"undated"`
	Deals    DailyDeals `json:"deals"`
	Changes  []View     `json:"changes"`

	Filters map[string]any `json:"-"`
}

// DailyDeals are the deals of a Daily; Total counts those past the limit too.
type DailyDeals struct {
	Data  []View `json:"data"`
	Total int    `json:"total"`
}

// dailyScope is the holder a daily is limited to ("" is no limit) and the
// human whose day it is ("" for the team).
func (ws *Workspace) dailyScope(o DailyOptions) (holder, user string, err error) {
	if o.Actor != nil {
		holder = o.Actor.Holder
	}
	switch {
	case o.Team && o.User != nil:
		return "", "", invalidValue("user", "give --user for one human's day, or --team for the holder's", "--user does not go with --team")
	case o.Team:
		return holder, "", nil
	case o.User != nil:
		if !users.validID(*o.User) {
			return "", "", invalidValue("user", "give a user ID (us_…): see kravis user list", "%q is not a user ID", *o.User).with("value", *o.User)
		}
		u, err := loadLinked(ws, "user", users, *o.User)
		switch {
		case err != nil:
			return "", "", err
		case u.Kind != KindHuman:
			return "", "", invalidValue("user", "give the agent's handler, "+u.Handler, "%s is an agent, and a day is a human's", u.ID).with("value", u.ID)
		case holder != "" && u.Holder != holder:
			return "", "", invalidValue("user", "give a human of "+holder, "%s works for another holder, %s", u.ID, u.Holder).with("value", u.ID)
		}
		return u.Holder, u.ID, nil
	case o.Actor == nil:
		return "", "", newError(CodeMissingActor, "pass --actor <user> or set KRAVIS_ACTOR, or give --user <human> or --team",
			"no actor was given, so whose day it is cannot be told")
	case o.Actor.Kind == KindHuman:
		return holder, o.Actor.ID, nil
	}
	return holder, o.Actor.Handler, nil
}

// Daily reports the day of a human or of a holder (docs/cli.md, Daily).
func (ws *Workspace) Daily(o DailyOptions) (*Daily, error) {
	if o.DealsLimit < 0 {
		return nil, InvalidFlag("deals-limit", nil, "--deals-limit must be 0 or more, not %d", o.DealsLimit)
	}
	holder, user, err := ws.dailyScope(o)
	if err != nil {
		return nil, err
	}
	loc, err := ws.location()
	if err != nil {
		return nil, err
	}
	ws = ws.remembering()
	now := ws.clock().In(loc)
	today := now.Format(dateLayout)
	weekEnd := now.AddDate(0, 0, (7-int(now.Weekday()))%7).Format(dateLayout) // Sunday is weekday 0

	out := &Daily{Overdue: []View{}, Today: []View{}, ThisWeek: []View{}, Undated: []View{}}
	tl, err := ws.ListTasks(TaskFilter{Holder: holder, Assignee: user}, ListOptions{Tags: o.Tags})
	if err != nil {
		return nil, err
	}
	for _, v := range tl.Data {
		switch due := v.text("due"); {
		case due == "":
			out.Undated = append(out.Undated, v)
		case due < today:
			out.Overdue = append(out.Overdue, v)
		case due == today:
			out.Today = append(out.Today, v)
		case due <= weekEnd:
			out.ThisWeek = append(out.ThisWeek, v)
		}
	}

	managed := func(d *Deal) bool { return user == "" || slices.Contains(d.Managers, user) }
	dl, err := deals.listByActivity(ws, holder, time.Time{}, ListOptions{Limit: o.DealsLimit, Tags: o.Tags}, managed, map[string]any{})
	if err != nil {
		return nil, err
	}
	out.Deals = DailyDeals{dl.Data, dl.Total}

	// Every tag filter was checked by the lists above.
	only, err := ws.dailyRecords(user, o.Tags)
	if err != nil {
		return nil, err
	}
	ch, err := ws.Changes(ChangesOptions{Since: o.Since, Holder: holder, only: only})
	if err != nil {
		return nil, err
	}
	out.Changes = ch.Data
	out.Filters = applied("holder", holder, "user", user, "today", today, "week_end", weekEnd, "since", ch.Filters["since"],
		"deals_limit", o.DealsLimit, "tag", tl.Filters["tag"], "any_tag", tl.Filters["any_tag"])
	return out, nil
}

// dailyRecords tells which records the changes of a daily cover: with a
// user, their tasks and deals, live or not, and the projects, tasks,
// interactions and notes of those deals; with tags, only records whose own or
// inherited tags match them, people and organizations among them when the
// daily is the team's. nil covers them all.
func (ws *Workspace) dailyRecords(user string, tags TagFilter) (func(*storage.Base) bool, error) {
	if user == "" && len(tags.All)+len(tags.Any) == 0 {
		return nil, nil
	}
	// work holds the user's deals and their projects, whatever their tags:
	// a record of an untagged deal may have the tag itself.
	work, covered := map[string]bool{}, map[string]bool{}
	inWork := func(id string) bool { return work[id] }
	in := ws.inheritance()
	if err := cover(ws, in, deals, tags, covered, func(d *Deal) bool {
		work[d.ID] = slices.Contains(d.Managers, user)
		return user == "" || work[d.ID]
	}); err != nil {
		return nil, err
	}
	if err := cover(ws, in, projects, tags, covered, func(p *Project) bool {
		work[p.ID] = work[p.Deal]
		return user == "" || work[p.ID]
	}); err != nil {
		return nil, err
	}
	if err := cover(ws, in, tasks, tags, covered, func(t *Task) bool {
		return user == "" || t.Assignee == user || work[t.Deal] || work[t.Project]
	}); err != nil {
		return nil, err
	}
	if err := cover(ws, in, interactions, tags, covered, func(i *Interaction) bool {
		return user == "" || slices.ContainsFunc(i.Deals, inWork) || slices.ContainsFunc(i.Projects, inWork)
	}); err != nil {
		return nil, err
	}
	if err := cover(ws, in, notes, tags, covered, func(n *Note) bool {
		return user == "" || slices.ContainsFunc(n.Subjects, inWork)
	}); err != nil {
		return nil, err
	}
	if err := cover(ws, in, people, tags, covered, func(*Person) bool { return user == "" }); err != nil {
		return nil, err
	}
	if err := cover(ws, in, organizations, tags, covered, func(*Organization) bool { return user == "" }); err != nil {
		return nil, err
	}
	return func(m *storage.Base) bool { return covered[m.ID] }, nil
}

// cover adds to covered the records of a type that keep accepts and whose
// own or inherited tags match. keep sees every record.
func cover[T any, P interface {
	*T
	storage.Record
}](ws *Workspace, in *inheritance, k *kind[T, P], tags TagFilter, covered map[string]bool, keep func(P) bool) error {
	rows, err := k.scan(ws)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if !keep(r.rec) {
			continue
		}
		all, err := k.tagsOf(in, r.rec)
		if err != nil {
			return err
		}
		if tags.match(all) {
			covered[r.id] = true
		}
	}
	return nil
}

// text is a text field of the view, "" when it lacks it.
func (v View) text(name string) string {
	var s string
	for _, f := range v {
		if f.Name == name {
			_ = json.Unmarshal(f.Value, &s)
		}
	}
	return s
}
