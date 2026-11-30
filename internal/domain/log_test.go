package domain

import (
	"slices"
	"testing"
	"time"
)

func TestEventPrefixes(t *testing.T) {
	now := time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)
	day := func(d int) time.Time { return now.AddDate(0, 0, -d) }
	for _, tt := range []struct {
		name         string
		since, until time.Time
		want         []string
	}{
		{"no since", time.Time{}, time.Time{}, []string{"events/"}},
		{"a day", day(1), time.Time{}, []string{"events/2026/11/23/", "events/2026/11/24/", "events/2026/11/25/"}},
		{"until", day(3), day(2), []string{"events/2026/11/21/", "events/2026/11/22/"}},
		{"months", day(90), time.Time{}, []string{"events/2026/08/", "events/2026/09/", "events/2026/10/", "events/2026/11/"}},
		{"years", day(800), time.Time{}, []string{"events/"}},
	} {
		if got := eventPrefixes(tt.since, tt.until, now); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
