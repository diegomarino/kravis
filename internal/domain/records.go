package domain

import (
	"errors"
	"regexp"

	"github.com/diegomarino/kravis/internal/storage"
)

// User kinds.
const (
	KindHuman = "human"
	KindAgent = "agent"
)

// User is someone who operates Kravis on behalf of one holder.
type User struct {
	storage.Base
	Holder string `json:"holder" jsonschema:"description=the own organization the user works for: it never changes"`
	Kind   string `json:"kind" jsonschema:"description=human or agent: it never changes"`
	// Handler is an agent's handler: a live human of the same holder.
	Handler string `json:"handler,omitempty" jsonschema:"description=an agent's handler: a live human of the same holder who answers for it"`
	// Person is the human's own person, if linked.
	Person string `json:"person,omitempty" jsonschema:"description=a human's own person: so they can take part in interactions and deals"`
	Name   string `json:"name,omitempty" jsonschema:"description=the user's name"`
	Live   bool   `json:"live" jsonschema:"description=whether the user can still act"`
}

// Organization is a company or group Kravis keeps track of. It has no
// holder: every holder shares it (DIRECTORY-INV-01).
type Organization struct {
	storage.Base
	Name    string   `json:"name" jsonschema:"description=the organization's name"`
	Domains []string `json:"domains,omitempty" jsonschema:"description=its domains: each one deduplicates"`
	Own     bool     `json:"own,omitempty" jsonschema:"description=an own organization: one that can be a holder"`
	Tags    []string `json:"tags,omitempty" jsonschema:"description=free tags: sorted and lowercase words joined by hyphens"`
	Live    bool     `json:"live" jsonschema:"description=whether the organization is still in use"`
}

// Person is an individual with whom a relationship is kept. It has a name,
// an email or both, and no holder.
type Person struct {
	storage.Base
	Name   string   `json:"name,omitempty" jsonschema:"description=the person's name"`
	Emails []string `json:"emails,omitempty" jsonschema:"description=the person's emails: each one deduplicates and works as an alias"`
	// Affiliations are sorted by organization, at most one per organization.
	Affiliations []Affiliation `json:"affiliations,omitempty" jsonschema:"description=the organizations the person belongs to: at most one affiliation per organization"`
	Tags         []string      `json:"tags,omitempty" jsonschema:"description=free tags: sorted and lowercase words joined by hyphens"`
	Live         bool          `json:"live" jsonschema:"description=whether the person is still in use"`
}

var users = newKind(kind[User, *User]{
	Type: Type{Name: "user", Dir: "users", Prefix: "us_",
		Order: "name compared as its slug, else the ID; then the ID"},
	compact: []compactField{{"id", ""}, {"name", ""}, {"live", "false"}, {"kind", ""}, {"holder", ""}, {"person", ""}},
	sortKey: func(u *User) string { return firstOf(u.Name, u.ID) },
	live:    func(u *User) bool { return u.Live },
	rules:   userRules,
	refs:    func(u *User) []string { return []string{u.Holder, u.Handler, u.Person} },
})

// Types lists every record type that has a declared view and order.
func Types() []Type {
	return []Type{users.Type, organizations.Type, people.Type, interactions.Type, tasks.Type, deals.Type, projects.Type, notes.Type}
}

func firstOf(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// A user's key is lowercase ASCII words joined by hyphens.
var userKey = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// UserPath is where the user with the given ID lives.
func UserPath(id string) string { return users.Path(id) }

// OrganizationPath is where the organization with the given ID lives.
func OrganizationPath(id string) string { return organizations.Path(id) }

// PersonPath is where the person with the given ID lives.
func PersonPath(id string) string { return people.Path(id) }

// Actor loads the user that acts. The user must exist and be live
// (IDENTITY-INV-05, WORKSPACE-INV-14); otherwise it is ACTOR_NOT_LIVE.
func (ws *Workspace) Actor(id string) (*User, error) {
	notLive := func(why string) *Error {
		return newError(CodeActorNotLive,
			"use a live user's ID, with --actor or KRAVIS_ACTOR, or store one with kravis workspace --set-actor <user>",
			"the actor %q %s", id, why).with("actor", id)
	}
	if !users.validID(id) {
		return nil, notLive("is not a user ID (us_…)")
	}
	u := &User{}
	if _, err := ws.Store.Load(UserPath(id), u); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, notLive("does not exist")
		}
		return nil, err
	}
	if !u.Live {
		return nil, notLive("is not live")
	}
	return u, nil
}
