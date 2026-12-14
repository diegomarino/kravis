// Package schema generates kravis schema: a JSON Schema for the input of
// each record type, generated from the annotated Go types of the domain,
// with the workspace's catalogs injected at run time.
package schema

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/invopop/jsonschema"

	"github.com/diegomarino/kravis/internal/domain"
)

// Extension is the key of what the standard keywords cannot say: defaults
// when a field is omitted, the list order and view, statuses with their
// categories and the error codes.
const Extension = "x-kravis"

// Names lists the record types that have a schema.
func Names() []string {
	var out []string
	for _, t := range domain.Types() {
		out = append(out, t.Name)
	}
	return out
}

// For returns the schema of a record type for the configuration of a
// holder. An unknown type is an INVALID_VALUE that lists the known ones.
func For(name string, cfg domain.Config) (*jsonschema.Schema, error) {
	var typ *domain.Type
	for _, t := range domain.Types() {
		if t.Name == name {
			typ = &t
		}
	}
	input := domain.InputFor(name)
	if typ == nil || input == nil {
		return nil, domain.InvalidFlag("type", Names(), "%q is not a record type", name)
	}
	r := &jsonschema.Reflector{ExpandedStruct: true, DoNotReference: true}
	s := r.Reflect(input)
	s.ID = ""
	s.Version = "https://json-schema.org/draft/2020-12/schema"
	s.Title = name
	s.Description = fmt.Sprintf("The fields of kravis %s create.", name)
	s.AdditionalProperties = jsonschema.FalseSchema

	cat := cfg.Catalogs
	switch name {
	case "user":
		enum(s, "kind", domain.Kinds())
		// An agent needs a handler and has no person, and a human has no handler.
		s.AllOf = []*jsonschema.Schema{
			{If: kindIs(domain.KindAgent), Then: &jsonschema.Schema{Required: []string{"handler"}, Not: &jsonschema.Schema{Required: []string{"person"}}}},
			{If: kindIs(domain.KindHuman), Then: &jsonschema.Schema{Not: &jsonschema.Schema{Required: []string{"handler"}}}},
		}
	case "person":
		items(s, "emails", &jsonschema.Schema{Type: "string", Pattern: emailPattern})
		items(s, "phones", &jsonschema.Schema{Type: "string", Pattern: domain.PhoneInputPattern(),
			AllOf: []*jsonschema.Schema{{Pattern: domain.PhoneDigitsPattern()}}})
		// A person has a name that is not blank, or an email.
		// Without an email, the ID comes from the name, so it needs a letter or digit with an ASCII form.
		nameSet := with(&jsonschema.Schema{Required: []string{"name"}}, "name", &jsonschema.Schema{Type: "string", Pattern: domain.SlugPattern})
		emailSet := with(&jsonschema.Schema{Required: []string{"emails"}}, "emails", &jsonschema.Schema{Type: "array", MinItems: ptr(1)})
		s.AnyOf = []*jsonschema.Schema{nameSet, emailSet}
		s.Required = nil
	case "organization":
		slugName(s)
		items(s, "domains", &jsonschema.Schema{Type: "string", Pattern: domainPattern,
			Not: &jsonschema.Schema{Pattern: providerPattern()}})
	case "interaction":
		enum(s, "channel", cat.Channels)
		enum(s, "direction", domain.Directions())
		items(s, "refs", refItem())
	case "project":
		slugName(s)
	case "task":
		enum(s, "purpose", cat.Purposes)
		recurrence(s)
		assigneeUnlessParent(s)
	case "deal":
		var stages []string
		for _, st := range cat.Pipelines[domain.DefaultPipeline].Stages {
			if st.Category != "lost" { // deal create refuses a lost stage: deal stage takes the reason
				stages = append(stages, st.Name)
			}
		}
		enum(s, "stage", stages)
		enum(s, "holder_role", cat.PartyRoles)
		items(s, "roles", &jsonschema.Schema{Type: "string", Enum: anys(cat.PartyRoles)})
	}

	// Work records take tags: any slug, or only those of the tag catalog when it is set.
	if p, ok := s.Properties.Get("tags"); ok {
		p.Items = &jsonschema.Schema{Type: "string", Pattern: domain.TagPattern}
		if cat.Tags != nil {
			p.Items.Enum = anys(cat.Tags)
			if len(cat.Tags) == 0 {
				p.Items.Not = &jsonschema.Schema{} // an empty catalog allows no tag
			}
		}
	}

	ext := map[string]any{
		"type":     name,
		"list":     map[string]any{"order": typ.Order, "compact": typ.Compact, "default_limit": domain.DefaultLimit},
		"errors":   domain.ErrorCodes(),
		"defaults": domain.Defaults(name),
	}
	if name == "task" {
		ext["statuses"] = cat.TaskStatuses
	}
	if name == "deal" {
		ext["stages"] = cat.Pipelines[domain.DefaultPipeline].Stages
		ext["lost_reasons"] = cat.LostReasons
	}
	s.Extras = map[string]any{Extension: ext}
	return s, nil
}

// The shapes of an organization's domain (lowercase labels) and of an email.
const (
	domainPattern = `^\s*[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?)+\s*$`
	emailPattern  = `^\s*[^@\s]+@[^@\s]+\.[^@\s]+\s*$`
)

// providerPattern matches the email providers, which are never an
// organization's domain, in any case: Kravis lowercases a domain before it
// compares it, and JSON Schema patterns have no case-insensitive flag.
func providerPattern() string {
	var alts []string
	for _, d := range domain.ProviderDomains() {
		alts = append(alts, caseless(d))
	}
	return `^\s*(` + caseless("www.") + `)?(` + strings.Join(alts, "|") + `)\s*$`
}

// caseless is a pattern that matches s in any case.
func caseless(s string) string {
	var b strings.Builder
	for _, r := range s {
		if u := unicode.ToUpper(r); u != r {
			fmt.Fprintf(&b, "[%c%c]", r, u)
		} else {
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return b.String()
}

// slugName requires a name the ID can come from: one with a letter or digit
// that has an ASCII form, as Slug needs.
func slugName(s *jsonschema.Schema) {
	if p, ok := s.Properties.Get("name"); ok {
		p.Pattern = domain.SlugPattern
	}
}

func enum(s *jsonschema.Schema, field string, values []string) {
	p, ok := s.Properties.Get(field)
	if ok && len(values) == 0 {
		p.Not = &jsonschema.Schema{} // an empty catalog allows no value
	}
	if ok {
		p.Enum = nil
		for _, v := range values {
			p.Enum = append(p.Enum, v)
		}
	}
}

func anys(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func ptr(n uint64) *uint64 { return &n }

// with gives s one property and returns it.
func with(s *jsonschema.Schema, name string, p *jsonschema.Schema) *jsonschema.Schema {
	s.Properties = jsonschema.NewProperties()
	s.Properties.Set(name, p)
	return s
}

// kindIs matches a user of the given kind.
func kindIs(kind string) *jsonschema.Schema {
	return with(&jsonschema.Schema{Required: []string{"kind"}}, "kind", &jsonschema.Schema{Const: kind})
}

// refItem is the shape of a reference, <source>:<kind>:<id>[@<scope>], and
// the account that the scoped sources need. The rest of what Kravis checks
// about a source's IDs (a Slack timestamp, a URL) it reports with a hint.
func refItem() *jsonschema.Schema {
	var scoped []string
	for _, sk := range domain.ScopedSources() {
		scoped = append(scoped, caseless(sk))
	}
	return &jsonschema.Schema{
		Type:    "string",
		Pattern: `^\s*[^:\s][^:]*:[^:\s][^:]*:.+`,
		If:      &jsonschema.Schema{Pattern: `^\s*(` + strings.Join(scoped, "|") + `):`},
		Then:    &jsonschema.Schema{Pattern: `^\s*[^:]+:[^:]+:[^@]+@\s*\S`},
	}
}

// recurrence says what a task's RRULE needs beyond being a string: a due
// date the series starts at, and a FREQ. The rest of RFC 5545 Kravis checks
// itself, and its error shows an example.
func recurrence(s *jsonschema.Schema) {
	s.AllOf = []*jsonschema.Schema{{If: &jsonschema.Schema{Required: []string{"recurrence"}}, Then: &jsonschema.Schema{Required: []string{"due"}}}}
	if r, ok := s.Properties.Get("recurrence"); ok {
		r.Pattern = `(^\s*(RRULE:)?|;)FREQ=(SECONDLY|MINUTELY|HOURLY|DAILY|WEEKLY|MONTHLY|YEARLY)(;|\s*$)`
	}
}

// assigneeUnlessParent says when a task needs an assignee: when it has no
// deal, project or interaction to take its deal's first manager from.
// Whether that deal has managers is known only when the task is created.
func assigneeUnlessParent(s *jsonschema.Schema) {
	var parents []*jsonschema.Schema
	for _, p := range []string{"deal", "project", "interaction"} {
		parents = append(parents, &jsonschema.Schema{Required: []string{p}})
	}
	s.AllOf = append(s.AllOf, &jsonschema.Schema{If: &jsonschema.Schema{Not: &jsonschema.Schema{AnyOf: parents}},
		Then: &jsonschema.Schema{Required: []string{"assignee"}}})
}

func items(s *jsonschema.Schema, field string, item *jsonschema.Schema) {
	if p, ok := s.Properties.Get(field); ok {
		p.Items = item
	}
}
