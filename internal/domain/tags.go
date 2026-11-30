package domain

import (
	"slices"
)

// TagPattern is the form of a tag, for kravis schema: lowercase letters and
// digits, words joined by hyphens.
const TagPattern = `^[a-z0-9]+(-[a-z0-9]+)*$`

// badTag refuses a tag that is not in its canonical form. Kravis does not
// fix it: the hint shows the canonical form when there is an obvious one.
func badTag(field, t string) *Error {
	hint := "a tag is lowercase letters and digits, words joined by hyphens, such as one-off or recurring"
	if s := Slug(t); s != "" {
		hint = "use " + s + ": " + hint
	}
	return invalidValue(field, hint, "%q is not a tag", t).with("value", t)
}

// checkTags checks tags given for a holder: each must already be in its
// canonical form and, when the workspace has a tag catalog, in it. The
// result is sorted without repeats; nil for none.
func (ws *Workspace) checkTags(holder, field string, in []string) ([]string, error) {
	out, err := tagForms(field, in)
	if err != nil {
		return nil, err
	}
	return out, ws.inTagCatalog(holder, field, out)
}

// tagForms checks that each tag is in its canonical form, and returns them
// sorted without repeats; nil for none.
func tagForms(field string, in []string) ([]string, error) {
	for _, t := range in {
		if !slugID.MatchString(t) {
			return nil, badTag(field, t)
		}
	}
	if len(in) == 0 {
		return nil, nil
	}
	return sortedIDs(in), nil
}

// inTagCatalog refuses a tag outside the holder's tag catalog, when there is one.
func (ws *Workspace) inTagCatalog(holder, field string, tags []string) error {
	allowed := ws.ConfigFor(holder).Catalogs.Tags
	for _, t := range tags {
		if allowed != nil && !slices.Contains(allowed, t) {
			return invalidValue(field, "use one of the allowed tags, or add it to catalogs.tags in config.json",
				"the tag %q is not in the tag catalog", t).with("allowed", allowed).with("value", t)
		}
	}
	return nil
}

// tagRules reports what is wrong with a record's tags.
func tagRules(tags []string) []string {
	for _, t := range tags {
		if !slugID.MatchString(t) {
			return []string{"the tag " + quote(t) + " is not lowercase words joined by hyphens"}
		}
	}
	if !slices.IsSorted(tags) || len(slices.Compact(slices.Clone(tags))) != len(tags) {
		return []string{"the tags are not sorted without repeats"}
	}
	return nil
}

// TagChange is how an update changes the tags: Set replaces them ("" in the
// CLI clears them), or Add and Remove edit them. Set goes with neither.
type TagChange struct {
	Set         *[]string
	Add, Remove []string
}

// given says whether the change touches the tags.
func (c TagChange) given() bool { return c.Set != nil || len(c.Add)+len(c.Remove) > 0 }

// checkTagChange checks a tag change. A tag to remove is taken as given,
// so a dropped or malformed tag that a record kept can be removed.
func (ws *Workspace) checkTagChange(holder string, c TagChange) (TagChange, error) {
	if c.Set != nil && len(c.Add)+len(c.Remove) > 0 {
		return c, invalidValue("tags", "give --tags to replace the tags, or --add-tag and --remove-tag to edit them, not both",
			"--tags replaces every tag, so it does not go with --add-tag or --remove-tag")
	}
	var out TagChange
	var err error
	if c.Set != nil {
		set, err := ws.checkTags(holder, "tags", *c.Set)
		if err != nil {
			return c, err
		}
		out.Set = &set
	}
	if out.Add, err = ws.checkTags(holder, "add-tag", c.Add); err != nil {
		return c, err
	}
	out.Remove = c.Remove
	return out, nil
}

// apply is the change on the tags a record has now: it runs on the version
// just read, at every attempt, so concurrent edits of other tags are kept.
func (c TagChange) apply(cur []string) []string {
	if c.Set != nil {
		return *c.Set
	}
	if !c.given() {
		return cur
	}
	out := slices.DeleteFunc(sortedIDs(slices.Concat(cur, c.Add)), func(t string) bool { return slices.Contains(c.Remove, t) })
	if len(out) == 0 {
		return nil
	}
	return out
}

// TagFilter narrows a list by tags: All must all be there, and one of Any.
type TagFilter struct {
	All, Any []string
}

// checkTagFilter checks a tag filter; a tag outside the catalog is
// INVALID_VALUE, as no record can have it.
func (ws *Workspace) checkTagFilter(holder string, f TagFilter) (TagFilter, error) {
	all, err := ws.checkTags(holder, "tag", f.All)
	if err != nil {
		return f, err
	}
	anyOf, err := ws.checkTags(holder, "any-tag", f.Any)
	return TagFilter{all, anyOf}, err
}

// match says whether a record with these tags passes the filter.
func (f TagFilter) match(tags []string) bool {
	for _, t := range f.All {
		if !slices.Contains(tags, t) {
			return false
		}
	}
	return len(f.Any) == 0 || slices.ContainsFunc(f.Any, func(t string) bool { return slices.Contains(tags, t) })
}
