package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Phone is one of a person's phone numbers (DIRECTORY-INV-05). The number is
// kept as typed, trimmed and with its inner whitespace collapsed; the
// extension is digits only. Within one person, the number and the extension
// together identify a phone. A phone never identifies a person.
type Phone struct {
	Number    string   `json:"number" jsonschema:"description=the number as typed: an optional + then digits with spaces or - . ( ) / between them"`
	Extension string   `json:"extension,omitempty" jsonschema:"description=the extension: digits only"`
	Types     []string `json:"types,omitempty" jsonschema:"description=vCard 4.0 TEL types (RFC 6350): work home text voice fax cell video pager textphone"`
}

// phoneTypes are the labels a phone may carry, in the order a phone keeps
// them: the general TYPE values work and home of vCard 4.0 (RFC 6350 §5.6),
// then the TEL types (§6.4.1).
var phoneTypes = []string{"work", "home", "text", "voice", "fax", "cell", "video", "pager", "textphone"}

// PhoneTypes lists the labels a phone may carry.
func PhoneTypes() []string { return slices.Clone(phoneTypes) }

// The limits of a phone: the digits of its number and of its extension.
const (
	phoneMinDigits     = 3
	phoneMaxDigits     = 20
	extensionMaxDigits = 10
	extensionMark      = ";ext="
)

// phoneNumberShape is the shape of a phone number, with sep the class of
// characters allowed between its digits.
func phoneNumberShape(sep string) string { return `\+?\(?[0-9](?:[` + sep + `().\-/]*[0-9])*` }

var (
	phoneNumberForm = regexp.MustCompile(`^` + phoneNumberShape(" ") + `$`)
	extensionForm   = regexp.MustCompile(`^[0-9]{1,10}$`)
)

// PhoneInputPattern is the shape of a phone as the flags take it, before
// it is trimmed: [type[,type…]:]number[;ext=N]. PhoneDigitsPattern counts
// the digits of its number. Together they accept what ParsePhone accepts.
func PhoneInputPattern() string {
	t := `\s*(?:` + strings.Join(phoneTypes, "|") + `)\s*`
	return `^(?:` + t + `(?:,` + t + `)*:)?\s*` + phoneNumberShape(`\s`) + `\s*(?:;ext=\s*[0-9]{1,10}\s*)?$`
}

// PhoneDigitsPattern says that the number of a phone, up to its extension,
// has 3 to 20 digits.
const PhoneDigitsPattern = `^[^0-9;]*(?:[0-9][^0-9;]*){3,20}(?:;.*)?$`

// NormalPhone is how phone numbers are compared: trimmed, with inner
// whitespace collapsed to one space.
func NormalPhone(s string) string { return strings.Join(strings.Fields(s), " ") }

// Key is what identifies a phone within one person: its number and its
// extension, written as the flags take them.
func (p Phone) Key() string {
	if p.Extension == "" {
		return p.Number
	}
	return p.Number + extensionMark + p.Extension
}

func phoneNumberProblem(n string) string {
	digits := 0
	for _, r := range n {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if n != NormalPhone(n) || !phoneNumberForm.MatchString(n) || digits < phoneMinDigits || digits > phoneMaxDigits {
		return fmt.Sprintf("%q is not a phone number such as +1 202 555 0143", n)
	}
	return ""
}

func extensionProblem(e string) string {
	if !extensionForm.MatchString(e) {
		return fmt.Sprintf("%q is not an extension: it is 1 to %d digits", e, extensionMaxDigits)
	}
	return ""
}

func phoneTypeProblem(t string) string {
	if !slices.Contains(phoneTypes, t) {
		return fmt.Sprintf("%q is not a phone type: use %s", t, strings.Join(phoneTypes, ", "))
	}
	return ""
}

// splitKey splits number[;ext=N] into the normal number, the extension and
// whether it has the extension mark.
func splitKey(s string) (number, ext string, hasExt bool) {
	number, ext, hasExt = strings.Cut(s, extensionMark)
	return NormalPhone(number), strings.TrimSpace(ext), hasExt
}

// ParsePhone reads a phone as the flags take it: [type[,type…]:]number[;ext=N].
// Types are kept in the order of PhoneTypes, without repeats.
func ParsePhone(s string) (Phone, error) {
	refuse := func(hint, problem string) *Error {
		return invalidValue("phone", hint, "%s", problem).with("value", strings.TrimSpace(s))
	}
	labels, rest, typed := strings.Cut(s, ":")
	if !typed {
		labels, rest = "", s
	}
	var p Phone
	number, ext, hasExt := splitKey(rest)
	if pr := phoneNumberProblem(number); pr != "" {
		return p, refuse("write it as [type[,type…]:]number[;ext=N], such as work,cell:+1 202 555 0143;ext=12", pr)
	}
	if pr := extensionProblem(ext); hasExt && pr != "" {
		return p, refuse("an extension is digits only, after ;ext=", pr)
	}
	p.Number, p.Extension = number, ext
	if typed {
		for _, t := range strings.Split(labels, ",") {
			t = strings.TrimSpace(t)
			if pr := phoneTypeProblem(t); pr != "" {
				return Phone{}, refuse("", pr).with("allowed", PhoneTypes())
			}
			p.Types = append(p.Types, t)
		}
		p.Types = sortedTypes(p.Types)
	}
	return p, nil
}

// sortedTypes puts types in the order of PhoneTypes, without repeats.
func sortedTypes(types []string) []string {
	var out []string
	for _, t := range phoneTypes {
		if slices.Contains(types, t) {
			out = append(out, t)
		}
	}
	return out
}

// parsePhones reads the phones of a write, in the order given. A phone given
// twice with the same types counts once; with other types it is refused.
func parsePhones(values []string) ([]Phone, error) {
	var out []Phone
	for _, v := range values {
		p, err := ParsePhone(v)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(out, func(q Phone) bool { return q.Key() == p.Key() })
		switch {
		case i < 0:
			out = append(out, p)
		case !slices.Equal(out[i].Types, p.Types):
			return nil, invalidValue("phone", "give each phone once, with all its types",
				"the phone %q is given twice with different types", p.Key()).with("value", p.Key())
		}
	}
	return out, nil
}

// addPhones adds phones to a list, in order: a phone the list has keeps its
// position and takes the new types.
func addPhones(list, add []Phone) []Phone {
	for _, p := range add {
		if i := slices.IndexFunc(list, func(q Phone) bool { return q.Key() == p.Key() }); i >= 0 {
			list[i].Types = p.Types
		} else {
			list = append(list, p)
		}
	}
	return list
}

// removePhones drops the phones whose number[;ext=N] is one of keys, both
// sides normalized the same way. The keys are not validated, so a stored
// value that is not a valid phone, written by hand, can still be removed.
func removePhones(list []Phone, keys []string) []Phone {
	var drop []string
	for _, k := range keys {
		n, e, _ := splitKey(k)
		drop = append(drop, Phone{Number: n, Extension: e}.Key())
	}
	return slices.DeleteFunc(list, func(p Phone) bool {
		return slices.Contains(drop, Phone{Number: NormalPhone(p.Number), Extension: strings.TrimSpace(p.Extension)}.Key())
	})
}

// phoneClashes are the phones of a create that the person it found does
// not have, with the same types (DIRECTORY-INV-02).
func phoneClashes(ex *Person, phones []Phone) []clash {
	var out []clash
	for _, p := range phones {
		i := slices.IndexFunc(ex.Phones, func(q Phone) bool { return q.Key() == p.Key() })
		out = append(out, clashing("phone", i < 0 || !slices.Equal(ex.Phones[i].Types, p.Types), p.Key(),
			"an email given belongs to %s, which does not have the phone %q with these types", ex.ID, p.Key()))
	}
	return out
}

// phoneNumbers are the numbers of phones, as stored.
func phoneNumbers(phones []Phone) []string {
	var out []string
	for _, p := range phones {
		out = append(out, p.Number)
	}
	return out
}

// phoneRules reports a person's phones that are malformed or repeated.
func phoneRules(p *Person) []string {
	var out []string
	for i, ph := range p.Phones {
		if pr := phoneNumberProblem(ph.Number); pr != "" {
			out = append(out, pr)
		}
		if ph.Extension != "" {
			if pr := extensionProblem(ph.Extension); pr != "" {
				out = append(out, pr)
			}
		}
		for j, t := range ph.Types {
			if pr := phoneTypeProblem(t); pr != "" {
				out = append(out, pr)
			}
			if slices.Contains(ph.Types[:j], t) {
				out = append(out, fmt.Sprintf("the phone %q has the type %q twice", ph.Key(), t))
			}
		}
		if slices.ContainsFunc(p.Phones[:i], func(q Phone) bool { return q.Key() == ph.Key() }) {
			out = append(out, fmt.Sprintf("phone %q is repeated", ph.Key()))
		}
	}
	return out
}
