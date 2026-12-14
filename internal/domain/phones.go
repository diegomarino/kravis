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
	Types     []string `json:"types,omitempty" jsonschema:"description=vCard 4.0 types (RFC 6350): the general work and home and the TEL types text voice fax cell video pager textphone"`
}

// Identity is what identifies a phone within its person, so the unknown
// members found on disk follow it when the list is rewritten.
func (p Phone) Identity() string { return p.key() }

// phoneTypes are the labels a phone may carry, in the order a phone keeps
// them: the general TYPE values work and home of vCard 4.0 (RFC 6350 §5.6),
// then the TEL types (§6.4.1).
var phoneTypes = []string{"work", "home", "text", "voice", "fax", "cell", "video", "pager", "textphone"}

// The limits of a phone: the digits of its number and of its extension.
const (
	phoneMinDigits     = 3
	phoneMaxDigits     = 20
	extensionMaxDigits = 10
	extensionMark      = ";ext="
)

// space is the whitespace a phone may carry: ASCII only, written so that Go
// and JSON Schema (ECMA-262) patterns read it the same way.
const space = `[ \t\n\v\f\r]`

func isSpace(r rune) bool { return strings.ContainsRune(" \t\n\v\f\r", r) }

// trimSpace trims the whitespace of space.
func trimSpace(s string) string { return strings.TrimFunc(s, isSpace) }

// normalPhone is how phone numbers are compared: trimmed, with inner
// whitespace collapsed to one space.
func normalPhone(s string) string { return strings.Join(strings.FieldsFunc(s, isSpace), " ") }

// phoneNumberShape is the shape of a phone number, with sep the class of
// characters allowed between its digits.
func phoneNumberShape(sep string) string { return `\+?\(?[0-9](?:(?:` + sep + `|[().\-/])*[0-9])*` }

// extensionShape is the shape of an extension.
var extensionShape = fmt.Sprintf(`[0-9]{1,%d}`, extensionMaxDigits)

var (
	phoneNumberForm = regexp.MustCompile(`^` + phoneNumberShape(" ") + `$`)
	extensionForm   = regexp.MustCompile(`^` + extensionShape + `$`)
)

// PhoneInputPattern is the shape of a phone as the flags take it, before
// it is trimmed: [type[,type…]:]number[;ext=N]. With PhoneDigitsPattern it
// accepts what parsePhone accepts.
func PhoneInputPattern() string {
	t := space + `*(?:` + strings.Join(phoneTypes, "|") + `)` + space + `*`
	return `^(?:` + t + `(?:,` + t + `)*:)?` + space + `*` + phoneNumberShape(space) + space +
		`*(?:;ext=` + space + `*` + extensionShape + space + `*)?$`
}

// PhoneDigitsPattern says that the number of a phone, up to its extension,
// has as many digits as a phone may have.
func PhoneDigitsPattern() string {
	return fmt.Sprintf(`^[^0-9;]*(?:[0-9][^0-9;]*){%d,%d}(?:;[\s\S]*)?$`, phoneMinDigits, phoneMaxDigits)
}

// key is what identifies a phone within one person: its number and its
// extension, written as the flags take them.
func (p Phone) key() string {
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
	if n != normalPhone(n) || !phoneNumberForm.MatchString(n) || digits < phoneMinDigits || digits > phoneMaxDigits {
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
	return normalPhone(number), trimSpace(ext), hasExt
}

// typePrefix splits the types off a phone written as
// [type[,type…]:]number[;ext=N]; typed says whether it has the colon.
func typePrefix(s string) (labels []string, rest string, typed bool) {
	before, rest, typed := strings.Cut(s, ":")
	if !typed {
		return nil, s, false
	}
	for _, t := range strings.Split(before, ",") {
		labels = append(labels, trimSpace(t))
	}
	return labels, rest, true
}

// parsePhone reads a phone as the flags take it: [type[,type…]:]number[;ext=N].
// Types are kept in the order of phoneTypes, without repeats.
func parsePhone(s string) (Phone, error) {
	refuse := func(hint, problem string) *Error {
		return invalidValue("phone", hint, "%s", problem).with("value", trimSpace(s))
	}
	labels, rest, _ := typePrefix(s)
	number, ext, hasExt := splitKey(rest)
	for _, t := range labels {
		if pr := phoneTypeProblem(t); pr != "" {
			hint := ""
			if strings.EqualFold(t, "tel") {
				hint = "drop tel: and give [type[,type…]:]number[;ext=N], such as work:+1 202 555 0143;ext=12"
			}
			return Phone{}, refuse(hint, pr).with("allowed", slices.Clone(phoneTypes))
		}
	}
	if pr := phoneNumberProblem(number); pr != "" {
		return Phone{}, refuse("write it as [type[,type…]:]number[;ext=N], such as work,cell:+1 202 555 0143;ext=12", pr)
	}
	if pr := extensionProblem(ext); hasExt && pr != "" {
		return Phone{}, refuse("an extension is digits only, after ;ext=", pr)
	}
	return Phone{Number: number, Extension: ext, Types: sortedTypes(labels)}, nil
}

// sortedTypes puts types in the order of phoneTypes, without repeats.
func sortedTypes(types []string) []string {
	var out []string
	for _, t := range phoneTypes {
		if slices.Contains(types, t) {
			out = append(out, t)
		}
	}
	return out
}

// sameTypes says whether two lists of types hold the same types, in any
// order: a phone written by hand may keep them in another order.
func sameTypes(a, b []string) bool {
	set := func(l []string) []string { return slices.Compact(slices.Sorted(slices.Values(l))) }
	return slices.Equal(set(a), set(b))
}

// parsePhones reads the phones of a write, in the order given. A phone given
// twice with the same types counts once; with other types it is refused.
func parsePhones(values []string) ([]Phone, error) {
	var out []Phone
	for _, v := range values {
		p, err := parsePhone(v)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(out, func(q Phone) bool { return q.key() == p.key() })
		switch {
		case i < 0:
			out = append(out, p)
		case !sameTypes(out[i].Types, p.Types):
			return nil, invalidValue("phone", "give each phone once, with all its types",
				"the phone %q is given twice with different types", p.key()).with("value", p.key())
		}
	}
	return out, nil
}

// addPhones adds phones to a list, in order: a phone the list has keeps its
// position and takes the new types, unless it has them already.
func addPhones(list, add []Phone) []Phone {
	for _, p := range add {
		i := slices.IndexFunc(list, func(q Phone) bool { return q.key() == p.key() })
		switch {
		case i < 0:
			list = append(list, p)
		case !sameTypes(list[i].Types, p.Types):
			list[i].Types = p.Types
		}
	}
	return list
}

// removePhones drops the phones whose number[;ext=N] is one of keys, both
// sides normalized the same way. A key may carry the types of the --phone
// form, which are ignored. The keys are not validated otherwise, so a
// stored value that is not a valid phone, written by hand, can still be
// removed.
func removePhones(list []Phone, keys []string) []Phone {
	var drop []string
	for _, k := range keys {
		if labels, rest, typed := typePrefix(k); typed && !slices.ContainsFunc(labels, func(t string) bool { return phoneTypeProblem(t) != "" }) {
			k = rest
		}
		n, e, _ := splitKey(k)
		drop = append(drop, Phone{Number: n, Extension: e}.key())
	}
	return slices.DeleteFunc(list, func(p Phone) bool {
		return slices.Contains(drop, Phone{Number: normalPhone(p.Number), Extension: trimSpace(p.Extension)}.key())
	})
}

// phoneClashes are the phones of a create that the person it found does
// not have, with the same types (DIRECTORY-INV-02).
func phoneClashes(ex *Person, phones []Phone) []clash {
	var out []clash
	for _, p := range phones {
		i := slices.IndexFunc(ex.Phones, func(q Phone) bool { return q.key() == p.key() })
		out = append(out, clashing("phone", i < 0 || !sameTypes(ex.Phones[i].Types, p.Types), p.key(),
			"an email given belongs to %s, which does not have the phone %q with these types", ex.ID, p.key()))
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
				out = append(out, fmt.Sprintf("the phone %q has the type %q twice", ph.key(), t))
			}
		}
		if slices.ContainsFunc(p.Phones[:i], func(q Phone) bool { return q.key() == ph.key() }) {
			out = append(out, fmt.Sprintf("the phone %q is repeated", ph.key()))
		}
	}
	return out
}
