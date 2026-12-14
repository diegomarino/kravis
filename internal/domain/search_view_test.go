package domain

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
	"unicode/utf8"
)

func TestASearchHitNeverCopiesItsSyntheticNamesFromTheRecord(t *testing.T) {
	raw := func(x any) json.RawMessage { b, _ := json.Marshal(x); return b }
	v := View{{Name: "id", Value: raw("pe_x")}, {Name: "type", Value: raw("own")}, {Name: "matches", Value: raw("own")},
		{Name: "updated_at", Value: raw("own")}}
	got := searchView("person", v, time.Unix(0, 0), nil)
	seen := map[string]int{}
	for _, f := range got {
		seen[f.Name]++
	}
	for _, n := range []string{"type", "matches", "updated_at", "id"} {
		if seen[n] != 1 {
			t.Errorf("%s appears %d times in %v", n, seen[n], got)
		}
	}
	if string(got[0].Value) != `"person"` {
		t.Errorf("type = %s", got[0].Value)
	}
}

// foldText takes a fast path for ASCII: it must fold every ASCII character
// as fold does, and keep one origin per character.
func TestFoldTextASCIIFastPath(t *testing.T) {
	for r := rune(0); r < utf8.RuneSelf; r++ {
		if got, want := foldText(string(r)), fold(string(r)); got.text != want || len(got.origin) != utf8.RuneCountInString(want) {
			t.Errorf("%q: foldText %+v, fold %q", r, got, want)
		}
	}
	// Mixed with characters that take the slow path, the origins still point at the original runes.
	got := foldText("Ab Ñu ß+1 202")
	if got.text != "ab nu ss+1 202" || fmt.Sprint(got.origin) != "[0 1 2 3 4 5 6 6 7 8 9 10 11 12]" {
		t.Errorf("%+v", got)
	}
}
