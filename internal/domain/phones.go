package domain

import (
	"encoding/json"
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
// members found on disk follow it when the list is rewritten. It keeps the
// number and the extension apart, so a number written by hand that holds
// ;ext= itself is not the phone with that extension.
func (p Phone) Identity() string {
	b, _ := json.Marshal([2]string{p.Number, p.Extension})
	return string(b)
}

// same says whether two phones are the same phone of a person: the same
// number and the same extension.
func (p Phone) same(q Phone) bool { return p.Number == q.Number && p.Extension == q.Extension }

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
	// maxSeparators bounds the characters between two digits, and with the
	// digits the length of a number.
	maxSeparators = 3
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

// phoneNumberShape is the shape of a phone number, with sep the whitespace
// allowed around its separators: between two digits, at most
// maxSeparators of ( ) . - /, each with whitespace around it or not.
func phoneNumberShape(sep string) string {
	return fmt.Sprintf(`\+?\(?[0-9](?:(?:%s)?(?:[().\-/](?:%s)?){0,%d}[0-9])*`, sep, sep, maxSeparators)
}

// extensionShape is the shape of an extension.
var extensionShape = fmt.Sprintf(`[0-9]{1,%d}`, extensionMaxDigits)

var (
	phoneNumberForm = regexp.MustCompile(`^` + phoneNumberShape(" ") + `$`)
	// hintSafe are the characters a value may hold to be shown inside a
	// command that a hint suggests: none that a shell reads.
	hintSafe      = regexp.MustCompile(`^[0-9A-Za-z+().\-/ ;=,:]*$`)
	extensionForm = regexp.MustCompile(`^` + extensionShape + `$`)
)

// PhoneInputPattern is the shape of a phone as the flags take it, before
// it is trimmed: [type[,type…]:]number[;ext=N]. With PhoneDigitsPattern it
// accepts what parsePhone accepts.
func PhoneInputPattern() string {
	t := space + `*(?:` + strings.Join(phoneTypes, "|") + `)` + space + `*`
	return `^(?:` + t + `(?:,` + t + `)*:)?` + space + `*` + phoneNumberShape(space+`+`) + space +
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
			return Phone{}, refuse(typeHint(t), pr).with("allowed", slices.Clone(phoneTypes))
		}
	}
	if phoneNumberProblem(number) != "" {
		return Phone{}, refuse(numberHint(rest), fmt.Sprintf("%q is not a phone number such as +1 202 555 0143", trimSpace(s)))
	}
	if pr := extensionProblem(ext); hasExt && pr != "" {
		return Phone{}, refuse("an extension is digits only, after ;ext=", pr)
	}
	return Phone{Number: number, Extension: ext, Types: sortedTypes(labels)}, nil
}

// typeHint says how to write a type that is not one of phoneTypes.
func typeHint(t string) string {
	switch l := strings.ToLower(t); {
	case l == "tel":
		return "drop tel: and give [type[,type…]:]number[;ext=N], such as work:+1 202 555 0143;ext=12"
	case l == "mobile":
		return "use cell for a mobile number, such as cell:+1 202 555 0143"
	case slices.Contains(phoneTypes, l):
		return fmt.Sprintf("types are lowercase: use %s", l)
	}
	return ""
}

// extensionStyle finds an extension written another way than ;ext=N: x12,
// ext. 12, extension 12, ;EXT=12 or ; ext=12.
var extensionStyle = regexp.MustCompile(`(?i)(?:[ \t]*;[ \t]*ext[ \t]*=|[ \t,]*\b(?:x|ext\.?|extension)[ \t.:]*)[ \t]*([0-9]+)[ \t]*$`)

// numberHint says how to write a phone whose number is not valid.
func numberHint(rest string) string {
	if m := extensionStyle.FindStringSubmatchIndex(rest); m != nil {
		number := normalPhone(rest[:m[0]])
		if phoneNumberProblem(number) == "" {
			return fmt.Sprintf("write the extension as ;ext=N, such as %q", number+extensionMark+rest[m[2]:m[3]])
		}
	}
	return "write it as [type[,type…]:]number[;ext=N], such as work,cell:+1 202 555 0143;ext=12"
}

// phoneIn is the number of a person reference that is a phone, number or
// number;ext=..., and whether it is one. The number is valid, so it holds no
// character a shell reads.
func phoneIn(ref string) (string, bool) {
	number, _, _ := splitKey(ref)
	return number, phoneNumberProblem(number) == ""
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
		i := slices.IndexFunc(out, p.same)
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
		i := slices.IndexFunc(list, p.same)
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
// removed: a number written by hand that holds ;ext= itself matches only
// itself, not the phone with that extension.
func removePhones(list []Phone, keys []string) []Phone {
	for _, k := range keys {
		if labels, rest, typed := typePrefix(k); typed && !slices.ContainsFunc(labels, func(t string) bool { return phoneTypeProblem(t) != "" }) {
			k = rest
		}
		whole := normalPhone(k)
		n, e, _ := splitKey(k)
		literal := func(p Phone) bool { return trimSpace(p.Extension) == "" && normalPhone(p.Number) == whole }
		match := func(p Phone) bool { return normalPhone(p.Number) == n && trimSpace(p.Extension) == e }
		if n != whole && slices.ContainsFunc(list, literal) {
			match = literal
		}
		list = slices.DeleteFunc(list, match)
	}
	return list
}

// phoneClashes are the phones of a create that the person it found does
// not have, with the same types (DIRECTORY-INV-02). Each clash names every
// phone that clashes; the error does not list the person's phones, which
// get --fields phones shows.
func phoneClashes(ex *Person, phones []Phone) []clash {
	var out []clash
	var values []string
	for _, p := range phones {
		i := slices.IndexFunc(ex.Phones, p.same)
		c := clashing("phone", false, p.key(), "an email given belongs to %s, which does not have the phone %q", ex.ID, p.key())
		switch {
		case i < 0:
			c.when = true
		case !sameTypes(ex.Phones[i].Types, p.Types):
			c = clashing("phone", true, p.key(), "an email given belongs to %s, which has the phone %q with the types %s, not %s",
				ex.ID, p.key(), typeList(ex.Phones[i].Types), typeList(p.Types))
		}
		if c.when {
			values = append(values, p.key())
			out = append(out, c)
		}
	}
	for i := range out {
		out[i].hint = fmt.Sprintf("kravis person get %s --fields phones shows its phones; change them with kravis person update %s --phone <phone>", ex.ID, ex.ID)
		out[i].details = map[string]any{"values": values}
	}
	return out
}

// typeList is how a message names a phone's types.
func typeList(types []string) string {
	if len(types) == 0 {
		return "none"
	}
	return strings.Join(types, ", ")
}

// phoneNumbers are the numbers of phones, as stored.
func phoneNumbers(phones []Phone) []string {
	var out []string
	for _, p := range phones {
		out = append(out, p.Number)
	}
	return out
}

// phoneProblem is a phone that breaks a rule, with what is wrong.
type phoneProblem struct {
	phone   Phone
	problem string
}

// phoneProblems lists the phones of a list that are malformed or repeated.
func phoneProblems(phones []Phone) []phoneProblem {
	var out []phoneProblem
	add := func(ph Phone, problem string) {
		if problem != "" {
			out = append(out, phoneProblem{ph, problem})
		}
	}
	for i, ph := range phones {
		add(ph, phoneNumberProblem(ph.Number))
		if ph.Extension != "" {
			add(ph, extensionProblem(ph.Extension))
		}
		for j, t := range ph.Types {
			add(ph, phoneTypeProblem(t))
			if slices.Contains(ph.Types[:j], t) {
				add(ph, fmt.Sprintf("the phone %q has the type %q twice", ph.key(), t))
			}
		}
		if slices.ContainsFunc(phones[:i], ph.same) {
			add(ph, fmt.Sprintf("the phone %q is repeated", ph.key()))
		}
	}
	return out
}

// firstBadPhone is the first phone of a list that breaks a rule, and what
// is wrong; problem is "" when there is none.
func firstBadPhone(phones []Phone) (phone Phone, problem string) {
	if ps := phoneProblems(phones); len(ps) > 0 {
		return ps[0].phone, ps[0].problem
	}
	return Phone{}, ""
}

// phoneRules reports a person's phones that are malformed or repeated.
func phoneRules(p *Person) []string {
	var out []string
	for _, pp := range phoneProblems(p.Phones) {
		out = append(out, pp.problem)
	}
	return out
}
