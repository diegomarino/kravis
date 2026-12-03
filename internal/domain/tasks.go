package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.jetify.com/typeid"

	"github.com/diegomarino/kravis/internal/storage"
)

// KeyTaskOrigin is the natural key of a task made from an interaction: the
// interaction and the purpose.
const KeyTaskOrigin = "task-origin"

// A task starts in this status, and a task with an interaction and no
// purpose gets this purpose.
const (
	initialStatus  = "todo"
	defaultPurpose = "follow-up"
)

// Task is something to do, answered for by one human and possibly carried
// out by one of their agents. Its description lives in the sidecar.
type Task struct {
	storage.Base
	Holder string `json:"holder" jsonschema:"description=the own organization the task is kept for"`
	Title  string `json:"title" jsonschema:"description=what is to be done"`
	Status string `json:"status" jsonschema:"description=a status of the catalog: it changes only with kravis task status"`
	// Category and Live follow the status in the catalog.
	Category string `json:"category" jsonschema:"description=the status's category: open or waiting or done or canceled"`
	Live     bool   `json:"live" jsonschema:"description=true while the category is open or waiting"`
	// Assignee is a live human of the holder.
	Assignee string `json:"assignee" jsonschema:"description=the human who answers for the task"`
	// Agent, if any, is an agent whose handler is the assignee.
	Agent string `json:"agent,omitempty" jsonschema:"description=the agent that carries it out: one the assignee handles"`
	// From is the interaction the task comes from; it never changes.
	From    string `json:"from,omitempty" jsonschema:"description=the interaction the task comes from: it never changes"`
	Purpose string `json:"purpose,omitempty" jsonschema:"description=why the task exists: a purpose of the catalog"`
	// Due is a date in the workspace timezone.
	Due string `json:"due,omitempty" jsonschema:"description=the due date in the workspace timezone"`
	// Recurrence, if any, is an RRULE (RFC 5545) without DTSTART: closing
	// the task creates the next one of its series. Series is the ID of the
	// series' first task and SeriesStart its due date, the rule's DTSTART,
	// kept on every task so it survives the first one's deletion.
	Recurrence  string `json:"recurrence,omitempty" jsonschema:"description=an RRULE (RFC 5545) such as FREQ=MONTHLY;BYMONTHDAY=-1: closing the task creates the next one"`
	Series      string `json:"series,omitempty" jsonschema:"description=the series the task belongs to: the ID of its first task"`
	SeriesStart string `json:"series_start,omitempty" jsonschema:"description=the due date of the series' first task: the start the rule counts from"`
	// Project or Deal is the task's work parent, never both. A task in a
	// project stores no deal: it takes it from the project (WORK-INV-01).
	Project string `json:"project,omitempty" jsonschema:"description=its parent project: a task in a project takes the project's deal"`
	Deal    string `json:"deal,omitempty" jsonschema:"description=its parent deal when the task is not in a project"`
	// Related are people, organizations, deals and projects (WORK-INV-08).
	Related storage.IDs `json:"related,omitempty" jsonschema:"description=related people and organizations and deals and projects"`
	Tags    []string    `json:"tags,omitempty" jsonschema:"description=free tags: sorted and lowercase words joined by hyphens"`
}

const dateLayout = "2006-01-02"

// typeIDForm is what a task or note ID looks like after its prefix: a TypeID suffix, 26
// characters of base32 that start with 0-7.
var typeIDForm = regexp.MustCompile(`^[0-7][0-9a-hjkmnp-tv-z]{25}$`)

// typeIDMonth is the folder of a task or note: the month, in UTC, of the time in its
// TypeID, so it never depends on the workspace timezone.
func typeIDMonth(id string) string {
	tid, err := typeid.FromString(id)
	if err != nil {
		return ""
	}
	b := tid.UUIDBytes()
	var ms int64
	for _, x := range b[:6] {
		ms = ms<<8 | int64(x)
	}
	return time.UnixMilli(ms).UTC().Format("2006-01")
}

var tasks = newKind(kind[Task, *Task]{
	Type: Type{Name: "task", Dir: "tasks", Prefix: "tk_",
		Order: "due, soonest first, tasks without a due date last; then the ID",
		group: typeIDMonth},
	compact: []compactField{{"id", ""}, {"title", ""}, {"live", "false"}, {"holder", ""},
		{"status", ""}, {"category", ""}, {"assignee", ""}, {"agent", ""}, {"due", ""}, {"project", ""}, {"deal", ""}},
	// Tasks without a due date sort after every date.
	sortKey:     func(t *Task) string { return firstOf(t.Due, "9999-99-99") },
	holder:      func(t *Task) string { return t.Holder },
	form:        typeIDForm,
	live:        func(t *Task) bool { return t.Live },
	keyKinds:    []string{KeyTaskOrigin, KeyTaskSeries},
	extraFields: []string{"description", "next_due"},
	keys:        taskKeys,
	rules:       taskRules,
	tags:        func(t *Task) []string { return t.Tags },
	refs: func(t *Task) []string {
		return append([]string{t.Holder, t.Assignee, t.Agent, t.From, t.Project, t.Deal}, t.Related...)
	},
})

// taskKeys are the record's natural keys: its origin, when it has one, and
// its place in its series, when it is in one.
func taskKeys(t *Task) []storage.Key {
	var keys []storage.Key
	if t.From != "" {
		keys = append(keys, storage.Key{Kind: KeyTaskOrigin, Value: "task|" + t.From + "|" + t.Purpose})
	}
	if t.Series != "" {
		keys = append(keys, storage.Key{Kind: KeyTaskSeries, Value: t.Series + "|" + t.Due})
	}
	return keys
}

// isLive says whether a status category counts as live: open and waiting do,
// done and canceled are kept but not live.
func isLive(category string) bool { return category == "open" || category == "waiting" }

// validDate says whether s is a date such as 2026-11-28.
func validDate(s string) bool {
	t, err := time.Parse(dateLayout, s)
	return err == nil && t.Format(dateLayout) == s
}

// taskRules reports what is wrong inside a task record, whatever else
// exists (WORK-INV-03..05, WORKSPACE-INV-06).
func taskRules(t *Task) []string {
	var out []string
	if !hasID("org_", t.Holder) {
		out = append(out, "the holder "+quote(t.Holder)+" is not an organization ID (org_<slug>)")
	}
	if strings.TrimSpace(t.Title) == "" {
		out = append(out, "a task needs a title")
	}
	if !slugID.MatchString(t.Status) {
		out = append(out, "the status "+quote(t.Status)+" is not a catalog value (a slug)")
	}
	switch {
	case !slices.Contains(statusCategories, t.Category):
		out = append(out, "the category "+quote(t.Category)+" is not one of "+strings.Join(statusCategories, ", "))
	case t.Live != isLive(t.Category):
		out = append(out, fmt.Sprintf("live is %t, but a task in category %s is live=%t", t.Live, t.Category, isLive(t.Category)))
	}
	if !hasID("us_", t.Assignee) {
		out = append(out, "the assignee "+quote(t.Assignee)+" is not a user ID (us_<key>)")
	}
	if t.Agent != "" && !hasID("us_", t.Agent) {
		out = append(out, "the agent "+quote(t.Agent)+" is not a user ID (us_<key>)")
	}
	if t.From != "" && !hasID("it_", t.From) {
		out = append(out, "the origin "+quote(t.From)+" is not an interaction ID (it_<date>-<slug>)")
	}
	switch {
	case t.From != "" && t.Purpose == "":
		out = append(out, "a task from an interaction needs a purpose")
	case t.Purpose != "" && !slugID.MatchString(t.Purpose):
		out = append(out, "the purpose "+quote(t.Purpose)+" is not a catalog value (a slug)")
	}
	if t.Due != "" && !validDate(t.Due) {
		out = append(out, "the due date "+quote(t.Due)+" is not a date such as 2026-11-28")
	}
	if t.Recurrence != "" {
		if _, err := checkRecurrence(t.Recurrence, t.Due); err != nil {
			out = append(out, "the recurrence is invalid: "+err.Error())
		}
		if t.Series == "" || !validDate(t.SeriesStart) {
			out = append(out, "a recurring task needs its series and the series' start date")
		}
	}
	if rest, ok := strings.CutPrefix(t.Series, "tk_"); t.Series != "" && (!ok || !typeIDForm.MatchString(rest)) {
		out = append(out, "the series "+quote(t.Series)+" is not a task ID (tk_<typeid>)")
	}
	switch {
	case t.Project != "" && t.Deal != "":
		out = append(out, "a task has at most one parent, and this one has the project "+t.Project+" and the deal "+t.Deal)
	case t.Project != "" && !hasID("pr_", t.Project):
		out = append(out, "the project "+quote(t.Project)+" is not a project ID (pr_<slug>)")
	case t.Deal != "" && !hasID("dl_", t.Deal):
		out = append(out, "the deal "+quote(t.Deal)+" is not a deal ID (dl_<slug>)")
	}
	return append(out, relatedRules("related record", t.Related)...)
}

// parseDate reads a date such as 2026-11-28; "" is no date.
func parseDate(field, s string) (string, error) {
	s = strings.TrimSpace(s)
	if s != "" && !validDate(s) {
		return "", invalidValue(field, "use a date such as 2026-11-28", "%q is not a date", s).with("value", s)
	}
	return s, nil
}

// category is the catalog's category of a status for a holder.
func (ws *Workspace) category(holder, status string) (string, bool) {
	for _, s := range ws.ConfigFor(holder).Catalogs.TaskStatuses {
		if s.Name == status {
			return s.Category, true
		}
	}
	return "", false
}

func statusNames(c Config) []string {
	names := make([]string, len(c.Catalogs.TaskStatuses))
	for i, s := range c.Catalogs.TaskStatuses {
		names[i] = s.Name
	}
	return names
}

// checkStatus refuses a status that is not in the holder's catalog and
// returns its category (WORKSPACE-AC-13). stale says the status was not just
// given: it is the one the task already had.
func (ws *Workspace) checkStatus(holder, status string, stale bool) (string, error) {
	if cat, ok := ws.category(holder, status); ok {
		return cat, nil
	}
	allowed := statusNames(ws.ConfigFor(holder))
	e := invalidValue("status", "use one of the allowed statuses", "the status %q is not in the task status catalog", status).
		with("allowed", allowed).with("value", status)
	if stale {
		e.Message = fmt.Sprintf("the status %q is no longer in the task status catalog, so this task must get another one first", status)
		e.Hint = "run kravis task status <task> <status> with one of the allowed statuses"
	}
	return "", e
}

// checkPurpose refuses a purpose that is not in the holder's catalog.
func (ws *Workspace) checkPurpose(holder, purpose string) error {
	allowed := ws.ConfigFor(holder).Catalogs.Purposes
	if slices.Contains(allowed, purpose) {
		return nil
	}
	return invalidValue("purpose", "use one of the allowed purposes", "the purpose %q is not in the purpose catalog", purpose).
		with("allowed", allowed).with("value", purpose)
}

// checkAssignment is WORK-INV-03 and -04 for the holder's task: the assignee
// is a live human of the holder, and the agent, if any, is a live agent of
// the holder that the assignee handles. newAssignee and newAgent say which
// were just given; only those are judged again, so a task whose people were
// deactivated after it was finished can still be edited.
func (ws *Workspace) checkAssignment(holder, assignee, agent string, newAssignee, newAgent bool) error {
	if newAssignee {
		u, err := loadLinked(ws, "assignee", users, assignee)
		if err != nil {
			return err
		}
		switch {
		case u.Kind != KindHuman:
			return invalidValue("assignee", "the assignee is a human; an agent goes in --agent", "%s is an agent, and a task is assigned to a human", assignee)
		case u.Holder != holder:
			return newError(CodeHolderMismatch, "choose a human of the task's holder", "%s works for %s, not for %s", assignee, u.Holder, holder).
				with("field", "assignee")
		case !u.Live:
			return invalidValue("assignee", "choose a live human", "%s is not live", assignee)
		}
	}
	if agent == "" || (!newAssignee && !newAgent) {
		return nil
	}
	a, err := loadLinked(ws, "agent", users, agent)
	if err != nil {
		return err
	}
	if newAgent {
		switch {
		case a.Kind != KindAgent:
			return invalidValue("agent", "the assigned agent is an agent user", "%s is a human, and --agent takes an agent", agent)
		case a.Holder != holder:
			return newError(CodeHolderMismatch, "choose an agent of the task's holder", "%s works for %s, not for %s", agent, a.Holder, holder).
				with("field", "agent")
		case !a.Live:
			return invalidValue("agent", "choose a live agent", "%s is not live", agent)
		}
	}
	if a.Handler != assignee {
		if newAgent {
			return invalidValue("agent", "choose an agent that the assignee handles", "the agent %s is handled by %s, not by the assignee %s", agent, a.Handler, assignee).
				with("value", agent)
		}
		return invalidValue("assignee", `give --agent <an agent of the new assignee>, or --agent "" to clear it`,
			"the agent %s is handled by %s, not by the new assignee %s", agent, a.Handler, assignee).with("value", assignee)
	}
	return nil
}

// TaskInput is what task create takes.
type TaskInput struct {
	Title       string   `json:"title" jsonschema:"pattern=\\S" jsonschema_extras:"x-cli=--title"`
	Assignee    string   `json:"assignee,omitempty" jsonschema:"pattern=^us_[a-z0-9]+(-[a-z0-9]+)*$,description=a live human of your holder: required without deal or project or interaction; otherwise the deal's first manager when omitted" jsonschema_extras:"x-cli=--assignee"`
	Agent       string   `json:"agent,omitempty" jsonschema:"pattern=^us_[a-z0-9]+(-[a-z0-9]+)*$,description=an agent that the assignee handles" jsonschema_extras:"x-cli=--agent"`
	Due         string   `json:"due,omitempty" jsonschema:"format=date,description=a date in the workspace timezone" jsonschema_extras:"x-cli=--due"`
	Purpose     string   `json:"purpose,omitempty" jsonschema:"description=a purpose of the catalog: follow-up when an interaction is given and none otherwise" jsonschema_extras:"x-cli=--purpose"`
	Interaction string   `json:"interaction,omitempty" jsonschema:"pattern=^it_.+,description=the origin: one task per interaction and purpose" jsonschema_extras:"x-cli=--interaction"` // the origin; the purpose is follow-up unless given
	Project     string   `json:"project,omitempty" jsonschema:"pattern=^pr_.+,description=the parent project of your holder: not with deal" jsonschema_extras:"x-cli=--project"`
	Deal        string   `json:"deal,omitempty" jsonschema:"pattern=^dl_.+,description=the parent deal of your holder: not with project" jsonschema_extras:"x-cli=--deal"`
	Related     []string `json:"related,omitempty" jsonschema:"description=people and organizations and deals and projects: deals and projects of your holder" jsonschema_extras:"x-cli=--related (repeatable)"`
	Tags        []string `json:"tags,omitempty" jsonschema:"description=free tags: lowercase words joined by hyphens" jsonschema_extras:"x-cli=--tag (repeatable)"`
	Description string   `json:"description,omitempty" jsonschema_extras:"x-cli=--description-file"`
	// Recurrence makes the task the first of a series; it needs a due date.
	Recurrence string `json:"recurrence,omitempty" jsonschema:"description=an RRULE (RFC 5545) without DTSTART such as FREQ=MONTHLY;BYMONTHDAY=-1: the task is the first of a series that starts at its due date" jsonschema_extras:"x-cli=--recurrence"`
}

// CreateTask creates a task of the actor's holder in todo, or returns the
// one that already has the same interaction and purpose (WORK-INV-05).
// Data that contradicts it is DEDUP_CONFLICT.
func (ws *Workspace) CreateTask(actorID string, in TaskInput, opt ViewOptions) (*Result, error) {
	if err := tasks.checkFields(opt); err != nil {
		return nil, err
	}
	actor, err := ws.Actor(actorID)
	if err != nil {
		return nil, err
	}
	holder := actor.Holder
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, invalidValue("title", "give --title", "a task needs a title")
	}
	// Without an assignee, the task goes to the first manager of its deal,
	// which is known once the parent is resolved below (DEALS-AC-03).
	assignee, agent := strings.TrimSpace(in.Assignee), strings.TrimSpace(in.Agent)
	due, err := parseDate("due", in.Due)
	if err != nil {
		return nil, err
	}
	rec := &Task{Holder: holder, Title: title, Assignee: assignee, Agent: agent, Due: due,
		Purpose: strings.TrimSpace(in.Purpose), Project: strings.TrimSpace(in.Project), Deal: strings.TrimSpace(in.Deal)}
	if strings.TrimSpace(in.Recurrence) != "" {
		if rec.Recurrence, err = checkRecurrence(in.Recurrence, rec.Due); err != nil {
			return nil, err
		}
	}
	givenProject, givenDeal := rec.Project, rec.Deal
	var givenRelated []string
	for _, ref := range in.Related {
		id, err := ws.relatedID("related", ref)
		if err != nil {
			return nil, err
		}
		givenRelated = append(givenRelated, id)
	}
	// The tag catalog is judged after the repeat check below, as the other
	// catalogs are; only the form is judged now.
	if rec.Tags, err = tagForms("tag", in.Tags); err != nil {
		return nil, err
	}
	if rec.Project != "" && rec.Deal != "" {
		return nil, invalidValue("project", "a task has one parent: give --project or --deal, not both",
			"a task has at most one parent, a project or a deal")
	}
	if ref := strings.TrimSpace(in.Interaction); ref != "" {
		it, err := loadLinked(ws, "interaction", interactions, ref)
		if err != nil {
			return nil, err
		}
		if it.Holder != holder {
			return nil, newError(CodeHolderMismatch, "a task can come only from an interaction of its own holder",
				"%s belongs to %s, not to %s", ref, it.Holder, holder).with("field", "interaction")
		}
		rec.From, rec.Purpose = ref, firstOf(rec.Purpose, defaultPurpose)
		// A create that repeats an earlier one finds its task before the
		// catalogs and the people are judged again: they may have changed
		// since, and the repeat must stay safe.
		ex, err := ws.taskWithOrigin(rec)
		if err != nil {
			return nil, err
		}
		if ex != nil {
			if err := sameTask(ex, rec, givenProject, givenDeal, givenRelated); err != nil {
				return nil, err
			}
			return ws.existingTask(ex, opt)
		}
	}
	parentTags, err := ws.resolveParent(rec, strings.TrimSpace(in.Interaction))
	if err != nil {
		return nil, err
	}
	if assignee == "" {
		if assignee, err = ws.dealManager(rec); err != nil {
			return nil, err
		}
		if assignee == "" {
			return nil, invalidValue("assignee", "give --assignee <a live human of your holder>", "a task needs an assignee")
		}
		rec.Assignee = assignee
	}
	if rec.Related, _, err = ws.checkRelated(holder, "related", in.Related); err != nil {
		return nil, err
	}
	if err := ws.inTagCatalog(holder, "tag", rec.Tags); err != nil {
		return nil, err
	}
	givenTags := rec.Tags
	rec.Tags = ws.inheritTags(holder, givenTags, parentTags)
	if rec.Category, err = ws.checkStatus(holder, initialStatus, false); err != nil {
		return nil, err
	}
	rec.Status, rec.Live = initialStatus, isLive(rec.Category)
	if rec.Purpose != "" {
		if err := ws.checkPurpose(holder, rec.Purpose); err != nil {
			return nil, err
		}
	}
	if err := ws.checkAssignment(holder, assignee, agent, true, true); err != nil {
		return nil, err
	}
	if in.Description != "" {
		rec.Text = &in.Description
	}
	tid, err := typeid.WithPrefix(strings.TrimSuffix(tasks.Prefix, "_"))
	if err != nil {
		return nil, err
	}
	rec.ID = tid.String()
	if rec.Recurrence != "" {
		// A create interrupted after its origin key was written completes
		// with the ID the key holds: the series is named after that ID.
		for _, k := range taskKeys(rec) {
			if owner, err := ws.Store.KeyOwner(k); err == nil {
				rec.ID = owner
			}
		}
		rec.Series, rec.SeriesStart = rec.ID, rec.Due
	}
	if problems := tasks.problems(rec); len(problems) > 0 {
		return nil, newError(CodeInvalidValue, "", "the task would be invalid: %s", problems[0])
	}

	got, found, err := storage.Create(ws.Store, rec, actorID, tasks.Path, tasks.keys)
	if errors.Is(err, storage.ErrKeyConflict) {
		return nil, ws.originConflict(rec, err)
	}
	if err != nil {
		return nil, err
	}
	if found {
		ex, _, err := tasks.load(ws, got)
		if err != nil {
			return nil, err
		}
		rec.Tags = givenTags // the inherited ones are no data of the caller's
		if err := sameTask(ex, rec, givenProject, givenDeal, givenRelated); err != nil {
			return nil, err
		}
		return ws.existingTask(ex, opt)
	}
	touched := touchedIf("from", rec.From != "", "purpose", rec.Purpose != "", "description", in.Description != "",
		"project", rec.Project != "", "deal", rec.Deal != "", "related", len(rec.Related) > 0, "tags", len(rec.Tags) > 0,
		"recurrence", rec.Recurrence != "", "series", rec.Series != "", "series_start", rec.SeriesStart != "")
	return ws.finishTask(opt, in.Description != "")(tasks.result(OutcomeCreated, rec, touched, opt))
}

// existingTask is the result of a create that found its task: the fields a
// created response would show for it.
func (ws *Workspace) existingTask(ex *Task, opt ViewOptions) (*Result, error) {
	touched := touchedIf("from", ex.From != "", "purpose", ex.Purpose != "",
		"project", ex.Project != "", "deal", ex.Deal != "", "related", len(ex.Related) > 0)
	// The description is in a sidecar: it is added when there is one.
	return ws.finishTask(opt, true)(tasks.result(OutcomeExisting, ex, touched, opt))
}

// resolveParent checks the parent a new task was given: a live project or a
// deal of its holder. Without one, a task from an interaction takes the
// interaction's only project or deal, and with several the parent must be
// chosen (WORK-INV-06). interaction is the origin given, or "". It returns the tags
// of what the task inherits from: its parent or, without one, its interaction.
func (ws *Workspace) resolveParent(rec *Task, interaction string) (tags []string, err error) {
	if rec.Project == "" && rec.Deal == "" && interaction != "" {
		it, _, err := interactions.load(ws, interaction)
		if err != nil {
			return nil, err
		}
		switch candidates := slices.Concat(it.Projects, it.Deals); len(candidates) {
		case 0:
			tags = it.Tags
		case 1:
			if strings.HasPrefix(candidates[0], "pr_") {
				rec.Project = candidates[0]
			} else {
				rec.Deal = candidates[0]
			}
		default:
			return nil, invalidValue("project", "choose one with --project or --deal",
				"the interaction %s is linked to %d deals and projects, so the task's parent must be chosen", interaction, len(candidates)).
				with("allowed", candidates)
		}
	}
	switch {
	case rec.Project != "":
		p, err := ws.holderProject(rec.Holder, "project", rec.Project)
		if err != nil {
			return nil, err
		}
		return p.Tags, projectAccepts(p)
	case rec.Deal != "":
		d, err := ws.holderDeal(rec.Holder, "deal", rec.Deal)
		if err != nil {
			return nil, err
		}
		return d.Tags, nil
	}
	return tags, nil
}

// dealManager is the first manager of a new task's deal, its own or its
// project's, or "" when it has none (DEALS-AC-03).
func (ws *Workspace) dealManager(rec *Task) (string, error) {
	deal := rec.Deal
	if rec.Project != "" {
		p, _, err := projects.load(ws, rec.Project)
		if err != nil {
			return "", err
		}
		deal = p.Deal
	}
	if deal == "" {
		return "", nil
	}
	d, _, err := deals.load(ws, deal)
	if err != nil || len(d.Managers) == 0 {
		return "", err
	}
	return d.Managers[0], nil
}

// projectAccepts refuses a closed project: it takes no live tasks
// (WORK-INV-09).
func projectAccepts(p *Project) error {
	if p.Live {
		return nil
	}
	return invalidValue("project", "reopen the project first: kravis project reopen "+p.ID,
		"the project %s is closed and accepts no new live tasks", p.ID).with("value", p.ID)
}

// taskWithOrigin returns the task that holds the origin of rec, or nil when
// there is none, or when an interrupted create left its key without a task.
func (ws *Workspace) taskWithOrigin(rec *Task) (*Task, error) {
	for _, k := range taskKeys(rec) {
		owner, err := ws.Store.KeyOwner(k)
		if errors.Is(err, storage.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ex, _, err := tasks.load(ws, owner)
		var e *Error
		if errors.As(err, &e) && e.Code == CodeNotFound {
			continue
		}
		return ex, err
	}
	return nil, nil
}

// originConflict names the task that already has the origin of rec.
func (ws *Workspace) originConflict(rec *Task, cause error) error {
	for _, k := range taskKeys(rec) {
		if owner, err := ws.Store.KeyOwner(k); err == nil && owner != rec.ID {
			e := dedupConflict("task", owner, "interaction", "the interaction %s already has a task with the purpose %s", rec.From, rec.Purpose)
			e.Cause = cause
			return e
		}
	}
	return cause
}

// sameTask is DEDUP_CONFLICT when the data a create sent contradicts the task
// it found: another title, or an assignee, agent or due date it gave that
// differs. A create never changes a record.
func sameTask(ex, rec *Task, project, deal string, related []string) error {
	clashes := []clash{}
	for _, r := range related {
		clashes = append(clashes, clashing("related", !slices.Contains(ex.Related, r), r, "%s is not related to %s", ex.ID, r))
	}
	for _, tag := range rec.Tags {
		clashes = append(clashes, clashing("tag", !slices.Contains(ex.Tags, tag), tag, "%s does not have the tag %s", ex.ID, tag))
	}
	return sameData("task", ex.ID, append(clashes,
		clashing("project", project != "" && ex.Project != project, project, "%s is in the project %q, not %q", ex.ID, ex.Project, project),
		clashing("deal", deal != "" && ex.Deal != deal, deal, "%s is in the deal %q, not %q", ex.ID, ex.Deal, deal),
		clashing("title", ex.Title != rec.Title, rec.Title, "%s already exists with the title %q, not %q", ex.ID, ex.Title, rec.Title),
		clashing("assignee", rec.Assignee != "" && ex.Assignee != rec.Assignee, rec.Assignee, "%s is assigned to %s, not to %s", ex.ID, ex.Assignee, rec.Assignee),
		clashing("agent", rec.Agent != "" && ex.Agent != rec.Agent, rec.Agent, "%s has the agent %q, not %q", ex.ID, ex.Agent, rec.Agent),
		clashing("due", rec.Due != "" && ex.Due != rec.Due, rec.Due, "%s is due %q, not %q", ex.ID, ex.Due, rec.Due),
		clashing("recurrence", rec.Recurrence != "" && ex.Recurrence != rec.Recurrence, rec.Recurrence, "%s has the recurrence %q, not %q", ex.ID, ex.Recurrence, rec.Recurrence))...)
}

// TaskChange is what task update takes; nil leaves a field as it is. The
// status, the origin and the purpose never change here.
type TaskChange struct {
	Title       *string
	Assignee    *string
	Agent       *string // "" clears it
	Due         *string // "" clears it
	Description *string // "" clears it
	// Recurrence replaces the task's RRULE; "" clears it, which ends the
	// series with this task.
	Recurrence *string
	// Status exists only to be refused: a status changes with its transition.
	Status        *string
	Related       []string
	RemoveRelated []string
	Tags          TagChange
}

// UpdateTask changes a task of the actor's holder; another holder's is
// NOT_FOUND (WORKSPACE-INV-02). The status changes only through
// SetTaskStatus (WORK-INV-07). A task whose status left the catalog must
// get a new one first.
func (ws *Workspace) UpdateTask(actorID, id string, ch TaskChange, opt ViewOptions) (*Result, error) {
	if err := tasks.checkFields(opt); err != nil {
		return nil, err
	}
	actor, err := ws.Actor(actorID)
	if err != nil {
		return nil, err
	}
	if _, _, err := tasks.loadIn(ws, actor.Holder, id); err != nil {
		return nil, err
	}
	if ch.Status != nil {
		return nil, invalidValue("status", "run kravis task status <task> <status>", "update cannot change the status: it changes only through task status").
			with("value", *ch.Status)
	}
	var due string
	if ch.Due != nil {
		if due, err = parseDate("due", *ch.Due); err != nil {
			return nil, err
		}
	}
	addRelated, _, err := ws.checkRelated(actor.Holder, "related", ch.Related)
	if err != nil {
		return nil, err
	}
	dropRelated, err := ws.relatedToDrop("remove-related", ch.RemoveRelated)
	if err != nil {
		return nil, err
	}
	tags, err := ws.checkTagChange(actor.Holder, ch.Tags)
	if err != nil {
		return nil, err
	}
	touched := touchedIf("title", ch.Title != nil, "assignee", ch.Assignee != nil, "agent", ch.Agent != nil,
		"due", ch.Due != nil, "description", ch.Description != nil, "related", len(addRelated)+len(dropRelated) > 0, "tags", tags.given(),
		"recurrence", ch.Recurrence != nil, "series", ch.Recurrence != nil, "series_start", ch.Recurrence != nil)
	rec, changed, err := tasks.updateIn(ws, actor.Holder, actorID, id, func(r *Task) error {
		cat, err := ws.checkStatus(r.Holder, r.Status, true)
		if err != nil {
			return err
		}
		// Category and live are computed on every write, so a catalog that
		// moved the status shows up in the record at the next edit.
		wasLive := r.Live
		r.Category, r.Live = cat, isLive(cat)
		prevAssignee, prevAgent := r.Assignee, r.Agent
		if ch.Title != nil {
			r.Title = strings.TrimSpace(*ch.Title)
		}
		if ch.Assignee != nil {
			r.Assignee = strings.TrimSpace(*ch.Assignee)
		}
		if ch.Agent != nil {
			r.Agent = strings.TrimSpace(*ch.Agent)
		}
		if ch.Due != nil {
			r.Due = due
		}
		if ch.Recurrence != nil {
			r.Recurrence = ""
			if strings.TrimSpace(*ch.Recurrence) != "" {
				if r.Recurrence, err = checkRecurrence(*ch.Recurrence, r.Due); err != nil {
					return err
				}
				if r.Series == "" {
					r.Series, r.SeriesStart = r.ID, r.Due
				}
			}
		}
		if r.Recurrence != "" && r.Due == "" {
			return invalidValue("due", "a recurring task keeps a due date: give --recurrence \"\" first to end its series",
				"a recurring task needs a due date")
		}
		r.Related = slices.DeleteFunc(sortedIDs(slices.Concat(r.Related, addRelated)), func(x string) bool { return slices.Contains(dropRelated, x) })
		r.Tags = tags.apply(r.Tags)
		reopened := r.Live && !wasLive
		if reopened && r.Project != "" {
			p, err := loadLinked(ws, "project", projects, r.Project)
			if err != nil {
				return err
			}
			if err := projectAccepts(p); err != nil {
				return err
			}
		}
		if err := ws.checkAssignment(r.Holder, r.Assignee, r.Agent, reopened || r.Assignee != prevAssignee, reopened && r.Agent != "" || r.Agent != prevAgent); err != nil {
			return err
		}
		if ch.Description != nil {
			cur, err := ws.Store.Text(tasks.Path(id))
			if err != nil {
				return err
			}
			if cur != *ch.Description {
				r.Text = ch.Description
			}
		}
		return nil
	})
	if errors.Is(err, storage.ErrKeyConflict) {
		return nil, invalidValue("due", "a series has one task per due date: choose another date",
			"another task of the series is already due %s", due).with("value", due)
	}
	if err != nil {
		return nil, err
	}
	return ws.finishTask(opt, ch.Description != nil)(tasks.result(outcome(changed), rec, touched, opt))
}

// SetTaskStatus moves a task of the actor's holder to a status of the
// catalog, with its category and live flag (WORK-INV-07, WORKSPACE-INV-06).
// Moving it to the status it has changes nothing. Closing a live recurring
// task creates the next task of its series first (WORK-INV-10).
func (ws *Workspace) SetTaskStatus(actorID, id, status string, opt ViewOptions) (*Result, error) {
	return ws.setTaskStatus(actorID, id, status, true, opt)
}

// setTaskStatus is SetTaskStatus; next false closes a recurring task without
// its successor, as closing its project does.
func (ws *Workspace) setTaskStatus(actorID, id, status string, next bool, opt ViewOptions) (*Result, error) {
	if err := tasks.checkFields(opt); err != nil {
		return nil, err
	}
	actor, err := ws.Actor(actorID)
	if err != nil {
		return nil, err
	}
	cur, _, err := tasks.loadIn(ws, actor.Holder, id)
	if err != nil {
		return nil, err
	}
	status = strings.TrimSpace(status)
	cat, err := ws.checkStatus(actor.Holder, status, false)
	if err != nil {
		return nil, err
	}
	if next && cur.Live && !isLive(cat) && cur.Recurrence != "" {
		if err := ws.createSuccessor(actorID, cur); err != nil {
			return nil, err
		}
	}
	rec, changed, err := tasks.updateIn(ws, actor.Holder, actorID, id, func(r *Task) error {
		// A task that becomes live again needs a live assignee and agent, as
		// a new one does (WORK-INV-03, WORK-INV-04).
		if isLive(cat) && r.Project != "" {
			p, err := loadLinked(ws, "project", projects, r.Project)
			if err != nil {
				return err
			}
			if err := projectAccepts(p); err != nil {
				return err
			}
		}
		if isLive(cat) && !r.Live {
			if err := ws.checkAssignment(r.Holder, r.Assignee, r.Agent, true, r.Agent != ""); err != nil {
				return err
			}
		}
		if !next && !isLive(cat) {
			r.Recurrence = "" // closed without its successor: the series ends here
		}
		r.Status, r.Category, r.Live = status, cat, isLive(cat)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ws.finishTask(opt, false)(tasks.result(outcome(changed), rec, []string{"status", "category"}, opt))
}

// DeleteTask deletes a task of the actor's holder that no record refers to;
// another holder's is NOT_FOUND. Its sidecar and its origin key go with it.
func (ws *Workspace) DeleteTask(actorID, id string, opt ViewOptions) (*Result, error) {
	actor, err := ws.Actor(actorID)
	if err != nil {
		return nil, err
	}
	var text string
	if wantsText(opt, "description") {
		if _, _, err := tasks.loadIn(ws, actor.Holder, id); err != nil {
			return nil, err
		}
		if text, err = ws.Store.Text(tasks.Path(id)); err != nil {
			return nil, err
		}
	}
	res, err := tasks.removeIn(ws, actor.Holder, actor.ID, id, opt)
	if err != nil {
		return nil, err
	}
	res.Data = withField(res.Data, "description", text)
	res.Data, err = ws.withTaskDeal(res.Data, map[string]string{})
	return res, err
}

// TaskFilter is what task list narrows by.
type TaskFilter struct {
	// Holder limits the list to one holder's tasks; "" is no limit.
	Holder    string
	Assignee  string
	Agent     string
	Category  string
	Overdue   bool   // live, with a due date before today in the workspace timezone
	DueBefore string // a date: only tasks due before it
	Project   string // only tasks in this project
	Deal      string // only tasks of this deal, or in its projects
	RelatedTo string // a person, organization, deal or project: related to it, its parent, or a participant of the source interaction
	Series    string // only tasks of this series
}

// ListTasks returns a page of tasks by due date. Live tasks only, unless
// All or a category is given.
func (ws *Workspace) ListTasks(f TaskFilter, opt ListOptions) (*ListResult, error) {
	if f.Category != "" {
		if !slices.Contains(statusCategories, f.Category) {
			return nil, InvalidFlag("category", statusCategories, "%q is not a task status category", f.Category)
		}
		opt.All = true // asking for a category asks for it whether live or not
	}
	before, err := parseDate("due-before", f.DueBefore)
	if err != nil {
		return nil, err
	}
	var today string
	if f.Overdue {
		loc, err := ws.location()
		if err != nil {
			return nil, err
		}
		today = ws.clock().In(loc).Format(dateLayout)
	}
	var dealProjects []string
	if f.Deal != "" {
		var err error
		if dealProjects, err = scanProjects(ws, func(p *Project) bool { return p.Deal == f.Deal }); err != nil {
			return nil, err
		}
	}
	var relatedTo string
	var relatedProjects []string
	if f.RelatedTo != "" {
		if relatedTo, err = ws.relatedID("related-to", f.RelatedTo); err != nil {
			return nil, err
		}
		if strings.HasPrefix(relatedTo, "dl_") {
			if relatedProjects, err = scanProjects(ws, func(p *Project) bool { return p.Deal == relatedTo }); err != nil {
				return nil, err
			}
		}
	}
	// A task from an interaction with the record is about it too.
	var fromRelated map[string]bool
	if relatedTo != "" {
		rows, err := interactions.scan(ws)
		if err != nil {
			return nil, err
		}
		fromRelated = map[string]bool{}
		for _, r := range rows {
			if slices.Contains(r.rec.Participants, relatedTo) {
				fromRelated[r.id] = true
			}
		}
	}
	keep := func(t *Task) bool {
		return (relatedTo == "" || slices.Contains(t.Related, relatedTo) || t.Project == relatedTo || t.Deal == relatedTo ||
			slices.Contains(relatedProjects, t.Project) || (t.From != "" && fromRelated[t.From])) &&
			(f.Project == "" || t.Project == f.Project) &&
			(f.Deal == "" || t.Deal == f.Deal || slices.Contains(dealProjects, t.Project)) &&
			(f.Assignee == "" || t.Assignee == f.Assignee) &&
			(f.Agent == "" || t.Agent == f.Agent) &&
			(f.Category == "" || t.Category == f.Category) &&
			(f.Series == "" || t.Series == f.Series) &&
			(!f.Overdue || (t.Live && t.Due != "" && t.Due < today)) &&
			(before == "" || (t.Due != "" && t.Due < before))
	}
	res, err := tasks.list(ws, f.Holder, opt, keep, applied("assignee", f.Assignee, "agent", f.Agent, "category", f.Category,
		"overdue", f.Overdue, "due_before", before, "project", f.Project, "deal", f.Deal, "related_to", relatedTo, "series", f.Series))
	if err != nil {
		return nil, err
	}
	cache := map[string]string{}
	for n, v := range res.Data {
		if res.Data[n], err = ws.withTaskDeal(v, cache); err != nil {
			return nil, err
		}
	}
	if wantsText(opt.View, "description") {
		for n, v := range res.Data {
			if res.Data[n], err = ws.addText(v, "description"); err != nil {
				return nil, err
			}
		}
	}
	for n, v := range res.Data {
		if res.Data[n], err = ws.withNextDue(v, opt.View); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// GetTask returns the view of a task. A read limited to a holder finds only
// that holder's tasks.
func (ws *Workspace) GetTask(holder, id string, opt ViewOptions) (*GetResult, error) {
	v, err := tasks.getIn(ws, holder, id, opt)
	if err == nil {
		v, err = ws.withTaskDeal(v, map[string]string{})
	}
	if err == nil && wantsText(opt, "description") {
		v, err = ws.addText(v, "description")
	}
	if err == nil {
		v, err = ws.withNextDue(v, opt)
	}
	if err != nil {
		return nil, err
	}
	return &GetResult{Data: v, Filters: holderFilter(holder)}, nil
}

// wantsText says whether the options ask for a sidecar field: --full or
// --fields with its name.
func wantsText(opt ViewOptions, field string) bool {
	return opt.Full || slices.Contains(opt.Fields, field)
}

// withField adds a text field to a view, when there is text.
func withField(v View, name, text string) View {
	if text == "" {
		return v
	}
	raw, _ := json.Marshal(text)
	return append(v, storage.Field{Name: name, Value: raw})
}

// addText reads the description of the task or deal a view shows.
func (ws *Workspace) addText(v View, field string) (View, error) {
	for _, f := range v {
		if f.Name == "id" {
			var id string
			if json.Unmarshal(f.Value, &id) != nil {
				break
			}
			path := tasks.Path(id)
			switch {
			case deals.validID(id):
				path = deals.Path(id)
			case projects.validID(id):
				path = projects.Path(id)
			case !tasks.validID(id):
				return v, nil
			}
			text, err := ws.Store.Text(path)
			return withField(v, field, text), err
		}
	}
	return v, nil
}

// finishTask adds the description to a write's result when the options ask
// for it or the write touched it.
func (ws *Workspace) finishTask(opt ViewOptions, touched bool) func(*Result, error) (*Result, error) {
	return func(res *Result, err error) (*Result, error) {
		if err != nil {
			return res, err
		}
		if res.Data, err = ws.withTaskDeal(res.Data, map[string]string{}); err != nil {
			return res, err
		}
		if res.Data, err = ws.withNextDue(res.Data, opt); err != nil || (!touched && !wantsText(opt, "description")) {
			return res, err
		}
		res.Data, err = ws.addText(res.Data, "description")
		return res, err
	}
}

// withNextDue adds next_due to the view of a recurring task when the options
// ask for it: the due date of the task that follows it in its series,
// absent when the rule has no more occurrences.
func (ws *Workspace) withNextDue(v View, opt ViewOptions) (View, error) {
	if !wantsText(opt, "next_due") {
		return v, nil
	}
	var id string
	recurring := false
	for _, f := range v {
		switch f.Name {
		case "id":
			_ = json.Unmarshal(f.Value, &id)
		case "recurrence":
			recurring = true
		}
	}
	// A full view shows the recurrence: without it, the task has none.
	if !tasks.validID(id) || (opt.Full && !recurring) {
		return v, nil
	}
	t, _, err := tasks.load(ws, id)
	var e *Error
	if errors.As(err, &e) && e.Code == CodeNotFound {
		return v, nil // deleted: the view is of what it was
	}
	if err != nil || t.Recurrence == "" {
		return v, err
	}
	loc, err := ws.location()
	if err != nil {
		return nil, err
	}
	return withField(v, "next_due", nextDue(t, loc)), nil
}

// withTaskDeal shows the deal of a task in a project, which it takes from
// the project and does not store, right after the project. dealOf caches
// the deal of each project already read.
func (ws *Workspace) withTaskDeal(v View, dealOf map[string]string) (View, error) {
	var id, project string
	for _, f := range v {
		switch f.Name {
		case "id":
			_ = json.Unmarshal(f.Value, &id)
		case "project":
			_ = json.Unmarshal(f.Value, &project)
		case "deal":
			return v, nil
		}
	}
	if project == "" || !tasks.validID(id) {
		return v, nil
	}
	deal, ok := dealOf[project]
	if !ok {
		p, _, err := projects.load(ws, project)
		var e *Error
		if errors.As(err, &e) && e.Code == CodeNotFound {
			return v, nil // a dangling project: check reports it
		}
		if err != nil {
			return nil, err
		}
		deal = p.Deal
		dealOf[project] = deal
	}
	if deal == "" {
		return v, nil
	}
	raw, _ := json.Marshal(deal)
	i := slices.IndexFunc(v, func(f storage.Field) bool { return f.Name == "project" })
	return slices.Insert(slices.Clone(v), i+1, storage.Field{Name: "deal", Value: raw}), nil
}

// tasksOf finds the tasks whose holder is id.
func tasksOf(ws *Workspace, id string) ([]string, error) {
	return scanTasks(ws, func(t *Task) bool { return t.Holder == id })
}

// liveTasksOf finds the live tasks that user is the assignee or agent of.
func (ws *Workspace) liveTasksOf(user string) ([]string, error) {
	return scanTasks(ws.strictly(), func(t *Task) bool { return t.Live && (t.Assignee == user || t.Agent == user) })
}

func scanTasks(ws *Workspace, match func(*Task) bool) ([]string, error) {
	rows, err := tasks.scan(ws)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		if match(r.rec) {
			out = append(out, r.id)
		}
	}
	slices.Sort(out)
	return out, nil
}

// configForCheck reads config.json for check; nil when it cannot be read,
// which check reports by itself.
func configForCheck(st *storage.Store) *Config {
	data, _, err := st.Raw(ConfigPath)
	if err != nil {
		return nil
	}
	c := Config{}
	if json.Unmarshal(data, &c) != nil || c.Validate() != nil {
		return nil
	}
	return &c
}

// auditTaskLinks reports what tasks refer to: records that do not exist, a
// holder that is not an own organization, people and interactions of another
// holder, an agent that the assignee does not handle, and a status the
// catalog no longer has or whose category or live flag the catalog
// contradicts. A purpose the catalog no longer has is grandfathered: a
// task's purpose never changes (WORKSPACE-INV-05).
func auditTaskLinks(st *storage.Store, add addFinding) error {
	ts, err := loadForCheck(st, tasks)
	if err != nil || len(ts) == 0 {
		return err
	}
	us, err := loadForCheck(st, users)
	if err != nil {
		return err
	}
	orgs, err := loadForCheck(st, organizations)
	if err != nil {
		return err
	}
	its, err := loadForCheck(st, interactions)
	if err != nil {
		return err
	}
	pe, err := loadForCheck(st, people)
	if err != nil {
		return err
	}
	ds, err := loadForCheck(st, deals)
	if err != nil {
		return err
	}
	ps, err := loadForCheck(st, projects)
	if err != nil {
		return err
	}
	cfg := configForCheck(st)
	for _, id := range slices.Sorted(maps.Keys(ts)) {
		t := ts[id]
		switch o, ok := orgs[t.rec.Holder]; {
		case !hasID("org_", t.rec.Holder):
		case !ok:
			add(FindingDanglingReference, t.path, "the holder %s does not exist", t.rec.Holder)
		case !o.rec.Own:
			add(FindingInvalidRecord, t.path, "the holder %s is not an own organization", t.rec.Holder)
		}
		assignee, hasAssignee := us[t.rec.Assignee]
		if hasID("us_", t.rec.Assignee) {
			switch {
			case !hasAssignee:
				add(FindingDanglingReference, t.path, "the assignee %s does not exist", t.rec.Assignee)
			case assignee.rec.Kind != KindHuman:
				add(FindingInvalidRecord, t.path, "the assignee %s is an agent, and a task is assigned to a human", t.rec.Assignee)
			case assignee.rec.Holder != t.rec.Holder:
				add(FindingInvalidRecord, t.path, "the assignee %s works for %s, not for the holder %s", t.rec.Assignee, assignee.rec.Holder, t.rec.Holder)
			case t.rec.Live && !assignee.rec.Live:
				add(FindingInvalidRecord, t.path, "the assignee %s is not live, and the task is", t.rec.Assignee)
			}
		}
		if hasID("us_", t.rec.Agent) {
			switch a, ok := us[t.rec.Agent]; {
			case !ok:
				add(FindingDanglingReference, t.path, "the agent %s does not exist", t.rec.Agent)
			case a.rec.Kind != KindAgent:
				add(FindingInvalidRecord, t.path, "the agent %s is a human, and the assigned agent is an agent", t.rec.Agent)
			case a.rec.Holder != t.rec.Holder:
				add(FindingInvalidRecord, t.path, "the agent %s works for %s, not for the holder %s", t.rec.Agent, a.rec.Holder, t.rec.Holder)
			case a.rec.Handler != t.rec.Assignee:
				add(FindingInvalidRecord, t.path, "the agent %s is handled by %s, not by the assignee %s", t.rec.Agent, a.rec.Handler, t.rec.Assignee)
			case t.rec.Live && !a.rec.Live:
				add(FindingInvalidRecord, t.path, "the agent %s is not live, and the task is", t.rec.Agent)
			}
		}
		if hasID("it_", t.rec.From) {
			switch it, ok := its[t.rec.From]; {
			case !ok:
				add(FindingDanglingReference, t.path, "the origin %s does not exist", t.rec.From)
			case it.rec.Holder != t.rec.Holder:
				add(FindingInvalidRecord, t.path, "the origin %s belongs to %s, not to the holder %s", t.rec.From, it.rec.Holder, t.rec.Holder)
			}
		}
		if hasID("pr_", t.rec.Project) {
			auditHolderLink(add, t.path, "project", t.rec.Project, t.rec.Holder, ps)
			if p, ok := ps[t.rec.Project]; ok && t.rec.Live && !p.rec.Live {
				add(FindingInvalidRecord, t.path, "the task is live, but its project %s is closed", t.rec.Project)
			}
		}
		if hasID("dl_", t.rec.Deal) {
			auditHolderLink(add, t.path, "deal", t.rec.Deal, t.rec.Holder, ds)
		}
		auditRelated(add, t.path, t.rec.Holder, "related record", t.rec.Related, orgs, pe, ds, ps)
		if cfg == nil {
			continue
		}
		conf := cfg.forHolder(t.rec.Holder)
		if slugID.MatchString(t.rec.Status) {
			i := slices.IndexFunc(conf.Catalogs.TaskStatuses, func(s Status) bool { return s.Name == t.rec.Status })
			switch {
			case i < 0:
				add(FindingValueNotInCatalog, t.path, "the status %q is not in the task status catalog for holder %s; the task must get another status",
					t.rec.Status, t.rec.Holder)
			case conf.Catalogs.TaskStatuses[i].Category != t.rec.Category:
				add(FindingInvalidRecord, t.path, "the category %q disagrees with the catalog, which puts %q in %q",
					t.rec.Category, t.rec.Status, conf.Catalogs.TaskStatuses[i].Category)
			case isLive(t.rec.Category) != t.rec.Live:
				add(FindingInvalidRecord, t.path, "live is %t, but the catalog puts %q in %q", t.rec.Live, t.rec.Status, t.rec.Category)
			}
		}
	}
	return nil
}
