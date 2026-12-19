package domain

import (
	"errors"
	"slices"
	"strings"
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

// Inherited is what a record above another gives it: its ID and its own
// tags that start with a configured prefix (WORKSPACE-INV-19).
type Inherited struct {
	ID   string   `json:"id"`
	Tags []string `json:"tags"`
}

// tagSource is a record type that can be above another: inheritance reads
// its own tags and its parents.
type tagSource interface {
	prefix() string
	tagNode(ws *Workspace, id string) (tags, parents []string, err error)
}

// tagSources are the types a record can inherit from.
var tagSources = []tagSource{deals, projects, interactions, people, organizations}

func (k *kind[T, P]) prefix() string { return k.Prefix }

// tagNode loads a record and returns its own tags and its parents.
func (k *kind[T, P]) tagNode(ws *Workspace, id string) (tags, parents []string, err error) {
	rec, _, err := k.load(ws, id)
	if err != nil {
		return nil, nil, err
	}
	if k.tags != nil {
		tags = k.tags(rec)
	}
	if k.parents != nil {
		parents = k.parents(rec)
	}
	return tags, parents, nil
}

// inheritance works out inherited tags for one read, loading each record
// above at most once.
type inheritance struct {
	ws    *Workspace
	nodes map[string]tagNode
}

type tagNode struct {
	tags, parents []string
	found         bool
}

func (ws *Workspace) inheritance() *inheritance {
	return &inheritance{ws: ws, nodes: map[string]tagNode{}}
}

// node is the record id as inheritance sees it; one that does not exist,
// or is of a type nothing inherits from, gives nothing.
func (in *inheritance) node(id string) (tagNode, error) {
	if n, ok := in.nodes[id]; ok {
		return n, nil
	}
	var n tagNode
	for _, src := range tagSources {
		if !strings.HasPrefix(id, src.prefix()) {
			continue
		}
		tags, parents, err := src.tagNode(in.ws, id)
		var e *Error
		if errors.As(err, &e) && e.Code == CodeNotFound {
			break // check reports a link to a record that is gone
		}
		if err != nil {
			return n, err
		}
		n = tagNode{tags: tags, parents: parents, found: true}
		break
	}
	in.nodes[id] = n
	return n, nil
}

// of returns what a record of holder with these parents inherits: every
// record above it once, nearest first and by ID, each with its own tags
// that start with a configured prefix and that the record could be given.
// Records with none are left out.
func (in *inheritance) of(holder string, parents []string) ([]Inherited, error) {
	cfg := in.ws.ConfigFor(holder)
	if len(cfg.InheritedTagPrefixes) == 0 || len(parents) == 0 {
		return nil, nil
	}
	var out []Inherited
	seen := map[string]bool{}
	for level := sortedIDs(parents); len(level) > 0; {
		var next []string
		for _, id := range level {
			if seen[id] || id == "" {
				continue
			}
			seen[id] = true
			n, err := in.node(id)
			if err != nil {
				return nil, err
			}
			if !n.found {
				continue
			}
			if tags := inheritable(cfg, n.tags); len(tags) > 0 {
				out = append(out, Inherited{ID: id, Tags: tags})
			}
			next = append(next, n.parents...)
		}
		level = slices.DeleteFunc(sortedIDs(next), func(id string) bool { return seen[id] })
	}
	return out, nil
}

// inheritable are the tags a record passes down: well formed, in the
// catalog when there is one, and with a configured prefix.
func inheritable(cfg Config, tags []string) []string {
	var out []string
	for _, t := range tags {
		if slugID.MatchString(t) && (cfg.Catalogs.Tags == nil || slices.Contains(cfg.Catalogs.Tags, t)) &&
			slices.ContainsFunc(cfg.InheritedTagPrefixes, func(p string) bool { return strings.HasPrefix(t, p) }) {
			out = append(out, t)
		}
	}
	return out
}

// allTags are a record's own tags and every inherited one.
func allTags(own []string, inherited []Inherited) []string {
	out := slices.Clone(own)
	for _, i := range inherited {
		out = append(out, i.Tags...)
	}
	return out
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
