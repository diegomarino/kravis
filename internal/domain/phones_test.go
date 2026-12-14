package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/diegomarino/kravis/internal/storage"
)

// phoneCases are inputs of --phone and what parsePhone makes of them: the
// stored phone, or "" when it is refused.
var phoneCases = []struct{ in, want string }{
	{"+1 202 555 0143", "{+1 202 555 0143  []}"},
	{"123", "{123  []}"},
	{"12345678901234567890", "{12345678901234567890  []}"},
	{"123456789012345678901", ""},
	{"12", ""},
	{"(202) 555-0143", "{(202) 555-0143  []}"},
	{"+1 202.555/0143", "{+1 202.555/0143  []}"},
	{" \t+1  202\n555 0143 ", "{+1 202 555 0143  []}"},
	{"cell , work,cell : +1 202 555 0156", "{+1 202 555 0156  [work cell]}"},
	{"home:+1 202 555 0143;ext=12", "{+1 202 555 0143 12 [home]}"},
	{"+1 202 555 0143 ;ext= 12 ", "{+1 202 555 0143 12 []}"},
	{"+1 202 555 0143;ext=1234567890", "{+1 202 555 0143 1234567890 []}"},
	{"+1 202 555 0143;ext=12345678901", ""},
	{"+1 202 555 0143;ext=", ""},
	{"+1 202 555 0143;EXT=12", ""},
	{"+1 202 555 0143;ext=1;ext=2", ""},
	{"+1 202 555 0143;ext=1:2", ""},
	{"+1 202 555 0143 ext. 12", ""},
	{"+1 202 555 0143 x12", ""},
	{"tel:+1 202 555 0143", ""},
	{"work,:+1 202 555 0143", ""},
	{":+1 202 555 0143", ""},
	{"WORK:+1 202 555 0143", ""},
	{"mobile:+1 202 555 0143", ""},
	{"+1 202 555 0143", ""}, // only ASCII whitespace separates
	{" +1 202 555 0143", ""},
	{"+1 202 555 0143\u0085", ""},
	{"+ 1 202 555 0143", ""},
	{"call me", ""},
	{"1---23", "{1---23  []}"},
	{"1----23", ""},
	{"(202)  -  555 - 0143", "{(202) - 555 - 0143  []}"},
	{"1 - - - 23", "{1 - - - 23  []}"},
	{"1 - - - - 23", ""},
	{"1" + strings.Repeat("-", 100000) + "23", ""},
	{"", ""},
}

func TestParsePhone(t *testing.T) {
	for _, c := range phoneCases {
		p, err := parsePhone(c.in)
		got := ""
		if err == nil {
			got = fmt.Sprint(p)
		} else if e := (*Error)(nil); !errors.As(err, &e) || e.Code != CodeInvalidValue || e.Details["field"] != "phone" {
			t.Errorf("%q: %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
	// The refusals say how to write what was meant.
	for in, hint := range map[string]string{
		"tel:+1 202 555 0143":          "drop tel:",
		"mobile:+1 202 555 0143":       "use cell",
		"WORK:+1 202 555 0143":         "use work",
		"pager:+1 202 555 0143 x12":    `"+1 202 555 0143;ext=12"`,
		"+1 202 555 0143, ext. 12":     `"+1 202 555 0143;ext=12"`,
		"+1 202 555 0143 extension 12": `"+1 202 555 0143;ext=12"`,
		"+1 202 555 0143;EXT=12":       `"+1 202 555 0143;ext=12"`,
		"+1 202 555 0143 ; ext = 12":   `"+1 202 555 0143;ext=12"`,
		"12 x3":                        "[type[,type…]:]number[;ext=N]",
		"call me":                      "[type[,type…]:]number[;ext=N]",
		"skype:+1 202 555 0143":        "",
	} {
		var e *Error
		if _, err := parsePhone(in); !errors.As(err, &e) || (hint == "") != (e.Hint == "") || !strings.Contains(e.Hint, hint) {
			t.Errorf("%q: %v (hint %q)", in, err, e.Hint)
		}
	}
	var e *Error
	if _, err := parsePhone("work:call me"); !errors.As(err, &e) || e.Message != `"work:call me" is not a phone number such as +1 202 555 0143` {
		t.Errorf("the message quotes the input: %v", err)
	}
}

func TestPhoneClashesNameEveryPhoneAndWhatThePersonHas(t *testing.T) {
	ex := &Person{Base: storage.Base{ID: "pe_ann"}, Phones: []Phone{{Number: "123", Types: []string{"work", "cell"}}}}
	ps, _ := parsePhones([]string{"123", "456", "cell,work:123;ext=1"})
	got := phoneClashes(ex, ps)
	if len(got) != 3 || !strings.HasSuffix(fmt.Sprintf(got[0].format, got[0].args...), `has the phone "123" with the types work, cell, not none`) ||
		!strings.HasSuffix(fmt.Sprintf(got[1].format, got[1].args...), `does not have the phone "456"`) {
		t.Fatalf("%+v", got)
	}
	if fmt.Sprint(got[2].details["values"]) != "[123 456 123;ext=1]" || !strings.Contains(got[2].hint, "--fields phones") {
		t.Errorf("%+v", got[2])
	}
	if _, problem := firstBadPhone(ex.Phones); problem != "" {
		t.Errorf("a valid phone: %s", problem)
	}
	for ref, want := range map[string]string{"+1 (202)  555-0143": "+1 (202) 555-0143", "123;ext=$(id)`id`": "123", "pe_ann": "", "123@example.com": ""} {
		if number, ok := phoneIn(ref); ok != (want != "") || (ok && number != want) {
			t.Errorf("phoneIn(%q) = %q, %v", ref, number, ok)
		}
	}
}

// The patterns kravis schema publishes accept what parsePhone accepts.
func TestPhonePatternsMatchParsePhone(t *testing.T) {
	input, digits := regexp.MustCompile(PhoneInputPattern()), regexp.MustCompile(PhoneDigitsPattern())
	for _, c := range append(phoneCases, struct{ in, want string }{"+1 202 555 0143;ext=12\n", "x"}) {
		_, err := parsePhone(c.in)
		if schema := input.MatchString(c.in) && digits.MatchString(c.in); schema != (err == nil) {
			t.Errorf("%q: schema accepts %v, parsePhone %v", c.in, schema, err)
		}
	}
}

func TestParsePhonesAndChanges(t *testing.T) {
	if _, err := parsePhones([]string{"work:123", "home:123"}); err == nil {
		t.Error("the same phone with other types")
	}
	ps, err := parsePhones([]string{"work,cell:123", "cell,work:123", "123;ext=4"})
	if err != nil || fmt.Sprint(ps) != "[{123  [work cell]} {123 4 []}]" {
		t.Errorf("%v %v", ps, err)
	}
	// Types in another order, written by hand, are the same types.
	list := []Phone{{Number: "123", Types: []string{"cell", "work"}}}
	if got := addPhones(slices.Clone(list), ps[:1]); !slices.Equal(got[0].Types, []string{"cell", "work"}) {
		t.Errorf("retyped to the same types: %v", got)
	}
	if clashes := phoneClashes(&Person{Phones: list}, ps[:1]); len(clashes) != 0 {
		t.Error("the same types in another order clash")
	}
	// A key in the --phone form loses its types; an unknown prefix is kept and matches nothing.
	list = []Phone{{Number: "123"}, {Number: "456", Extension: "7"}, {Number: "call  me"}}
	got := removePhones(slices.Clone(list), []string{"work,cell:123", "mobile:456;ext=7", "call me"})
	if fmt.Sprint(got) != "[{456 7 []}]" {
		t.Errorf("removed: %v", got)
	}
	// A phone given again without types loses them.
	if got := addPhones([]Phone{{Number: "1 2 3", Types: []string{"work"}}}, []Phone{{Number: "1 2 3"}}); got[0].Types != nil {
		t.Errorf("an untyped phone keeps its types: %v", got)
	}
	// An update adds, then removes; an empty extension on a removal is none.
	list = removePhones(addPhones([]Phone{{Number: "123"}}, []Phone{{Number: "456"}}), []string{"456", "123;ext="})
	if len(list) != 0 {
		t.Errorf("add then remove: %v", list)
	}
	if (Phone{Number: "123", Extension: "4"}).Identity() == (Phone{Number: "123;ext=4"}).Identity() {
		t.Error("identity")
	}
}

// FuzzPhonePatterns checks that the patterns kravis schema publishes accept
// what parsePhone accepts, for any input.
func FuzzPhonePatterns(f *testing.F) {
	for _, c := range phoneCases {
		f.Add(c.in)
	}
	input, digits := regexp.MustCompile(PhoneInputPattern()), regexp.MustCompile(PhoneDigitsPattern())
	f.Fuzz(func(t *testing.T, s string) {
		_, err := parsePhone(s)
		if schema := input.MatchString(s) && digits.MatchString(s); schema != (err == nil) {
			t.Errorf("%q: schema accepts %v, parsePhone %v", s, schema, err)
		}
	})
}

// A number written by hand that holds ;ext= itself is not the phone with
// that extension: a removal takes the one written as given.
func TestRemovePhonesTellsANumberWithExtFromAnExtension(t *testing.T) {
	list := []Phone{{Number: "123;ext=4"}, {Number: "123", Extension: "4", Types: []string{"work"}}}
	if got := removePhones(slices.Clone(list), []string{"123;ext=4"}); fmt.Sprint(got) != "[{123 4 [work]}]" {
		t.Errorf("removed: %v", got)
	}
	if got := removePhones(list[1:], []string{"123;ext=4"}); len(got) != 0 {
		t.Errorf("the phone with the extension stays: %v", got)
	}
	if _, problem := firstBadPhone(list); strings.Contains(problem, "repeated") {
		t.Errorf("two different phones are reported as one: %s", problem)
	}
}

// A hint never shows a value from disk inside a command when a shell would
// read it.
func TestRemoveHintNeverEmbedsAShellValue(t *testing.T) {
	for _, n := range []string{"$(touch x)", "`id`", "a\"b", "x; rm -rf ~", "1|2", "1>2", "1&2", "$HOME", "1\n2"} {
		h := removeHint("pe_ann", Phone{Number: n})
		if strings.Contains(h, n) || strings.Contains(h, "--remove-phone \"") {
			t.Errorf("%q: %s", n, h)
		}
	}
	if h := removeHint("pe_ann", Phone{Number: "call  me", Extension: "1"}); !strings.Contains(h, `--remove-phone "call  me;ext=1"`) {
		t.Errorf("a plain value: %s", h)
	}
}
