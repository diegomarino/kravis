package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
	"go.jetify.com/typeid"

	"github.com/diegomarino/kravis/internal/storage"
)

// KeyTaskSeries is the natural key of a task of a series: the series and the
// due date, so a series has at most one task per date and a successor is
// created once.
const KeyTaskSeries = "task-series"

// recurrenceHint shows what a recurrence looks like.
const recurrenceHint = "give an RRULE (RFC 5545) such as FREQ=MONTHLY;BYMONTHDAY=-1 or FREQ=WEEKLY;BYDAY=MO,TH"

// parseRule reads a recurrence, an RRULE of RFC 5545 without DTSTART: the
// series starts at its first task's due date. A date or local time in UNTIL
// is read in loc, the workspace timezone.
func parseRule(rule string, loc *time.Location) (*rrule.ROption, error) {
	if strings.ContainsAny(rule, "\r\n") || strings.Contains(rule, "DTSTART") {
		return nil, errors.New("a recurrence has no DTSTART: the series starts at the due date of its first task")
	}
	opt, err := rrule.StrToROptionInLocation(rule, loc)
	if err != nil {
		return nil, err
	}
	// RFC 5545 makes INTERVAL and COUNT positive; the library reads 0 as
	// absent, and a negative COUNT as no limit.
	for _, part := range strings.Split(strings.TrimPrefix(rule, "RRULE:"), ";") {
		k, v, _ := strings.Cut(part, "=")
		if n, err := strconv.Atoi(v); (k == "INTERVAL" || k == "COUNT") && err == nil && n < 1 {
			return nil, fmt.Errorf("%s must be 1 or more", k)
		}
	}
	switch {
	case len(opt.Byeaster) > 0:
		return nil, errors.New("BYEASTER is not part of RFC 5545")
	case opt.Count != 0 && !opt.Until.IsZero():
		return nil, errors.New("an RRULE has COUNT or UNTIL, not both")
	}
	if _, err := rrule.NewRRule(*opt); err != nil {
		return nil, err
	}
	return opt, nil
}

// checkRecurrence validates a recurrence for a task due on due and returns
// it as stored: trimmed and without an RRULE: prefix.
func checkRecurrence(rule, due string) (string, error) {
	rule = strings.TrimPrefix(strings.TrimSpace(rule), "RRULE:")
	if _, err := parseRule(rule, time.UTC); err != nil {
		return "", invalidValue("recurrence", recurrenceHint, "%q is not a valid recurrence: %v", rule, err).with("value", rule)
	}
	if due == "" {
		return "", invalidValue("due", "give --due: the series starts at it", "a recurring task needs a due date")
	}
	return rule, nil
}

// midnight is the start of a date in loc.
func midnight(date string, loc *time.Location) (time.Time, bool) {
	d, err := time.ParseInLocation(dateLayout, date, loc)
	return d, err == nil
}

// nextDue is the due date of the task that follows t in its series: the
// rule's first occurrence on a day after t's due date, counted from the
// series' start in loc. "" when the rule has no more occurrences.
func nextDue(t *Task, loc *time.Location) string {
	if t.Recurrence == "" {
		return ""
	}
	start, ok1 := midnight(t.SeriesStart, loc)
	due, ok2 := midnight(t.Due, loc)
	opt, err := parseRule(t.Recurrence, loc)
	if !ok1 || !ok2 || err != nil {
		return ""
	}
	opt.Dtstart = start
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return ""
	}
	next := r.After(due.AddDate(0, 0, 1), true)
	if next.IsZero() {
		return ""
	}
	return next.In(loc).Format(dateLayout)
}

// createSuccessor creates the task that follows t in its series, before t is
// closed, so a series never ends up closed without its next task. Its key,
// the series and the new due date, makes a repeat or a concurrent close find
// the same task instead of making another. Nothing is created when the rule
// has no more occurrences.
func (ws *Workspace) createSuccessor(actorID string, t *Task) error {
	loc, err := ws.location()
	if err != nil {
		return err
	}
	next := nextDue(t, loc)
	if next == "" {
		return nil
	}
	rec := &Task{Holder: t.Holder, Title: t.Title, Assignee: t.Assignee, Agent: t.Agent, Due: next,
		Project: t.Project, Deal: t.Deal, Tags: t.Tags, Recurrence: t.Recurrence, Series: t.Series, SeriesStart: t.SeriesStart}
	if _, err := ws.resolveParent(rec, ""); err != nil {
		return err
	}
	if rec.Category, err = ws.checkStatus(rec.Holder, initialStatus, false); err != nil {
		return err
	}
	rec.Status, rec.Live = initialStatus, isLive(rec.Category)
	if err := ws.checkAssignment(rec.Holder, rec.Assignee, rec.Agent, true, rec.Agent != ""); err != nil {
		return err
	}
	tid, err := typeid.WithPrefix(strings.TrimSuffix(tasks.Prefix, "_"))
	if err != nil {
		return err
	}
	rec.ID = tid.String()
	if problems := tasks.problems(rec); len(problems) > 0 {
		return newError(CodeInvalidValue, "", "the next task of the series would be invalid: %s", problems[0])
	}
	// A key without its task means another close is creating it right now,
	// or crashed doing so: the next attempt finds the task, or completes it
	// with the ID the key holds.
	for range storage.Attempts {
		_, _, err = storage.Create(ws.Store, rec, actorID, tasks.Path, taskKeys)
		if !errors.Is(err, storage.ErrKeyConflict) {
			return err
		}
	}
	return err
}
