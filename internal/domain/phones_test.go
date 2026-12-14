package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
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
	{"cell , work,cell : +34 600 123 456", "{+34 600 123 456  [work cell]}"},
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
	var e *Error
	if _, err := parsePhone("tel:+1 202 555 0143"); !errors.As(err, &e) || !strings.Contains(e.Hint, "drop tel:") {
		t.Errorf("a tel URI: %v", err)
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
	if clashes := phoneClashes(&Person{Phones: list}, ps[:1]); clashes[0].when {
		t.Error("the same types in another order clash")
	}
	// A key in the --phone form loses its types; an unknown prefix is kept and matches nothing.
	list = []Phone{{Number: "123"}, {Number: "456", Extension: "7"}, {Number: "call  me"}}
	got := removePhones(slices.Clone(list), []string{"work,cell:123", "mobile:456;ext=7", "call me"})
	if fmt.Sprint(got) != "[{456 7 []}]" {
		t.Errorf("removed: %v", got)
	}
	if (Phone{Number: "123", Extension: "4"}).Identity() != "123;ext=4" {
		t.Error("identity")
	}
}
