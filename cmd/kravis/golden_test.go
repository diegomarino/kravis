package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// The golden snapshots keep the exact output of every contract case, so a
// change to an output shows in the diff of a pull request and is accepted on
// purpose. One file per command under testdata/golden/, one section per case,
// in the order of contract_cases_test.go.
//
//	go test ./cmd/kravis -run TestGolden -update
//
// rewrites them. The clock is fixed by newEnv. What a run generates is
// normalized to a placeholder: the workspace and home folders, the IDs the
// world could not spell in advance ({task}, {note}, ...), the random part of
// any other TypeID, and cursors.

// outputDir holds the snapshots; -update is the flag of schema_test.go.
var outputDir = filepath.Join(testdataDir(), "golden")

func TestGolden(t *testing.T) {
	tree := treeOf(t)
	w := newContractWorlds(t)
	sections := map[string][]string{} // file -> sections
	partial := map[string]bool{}      // files with a case that did not finish (skipped)
	cases := contractCases()
	ran := 0
	for i, c := range cases {
		file := goldenFile(tree, c)
		name := fmt.Sprintf("%03d %s: %s", i, c.State, strings.Join(c.Args, " "))
		t.Run(name, func(t *testing.T) {
			ran++
			finished := false
			defer func() { partial[file] = partial[file] || !finished }()
			e, v := w.instance(t, c.State)
			_, _, r := execContractCase(t, e, v, c)
			sections[file] = append(sections[file], goldenSection(e, v, c, r))
			finished = true
		})
	}
	if t.Failed() || ran != len(cases) {
		return // a filtered run snapshots nothing: it cannot tell what is stale
	}
	want := map[string]bool{}
	for file, secs := range sections {
		want[file] = true
		if partial[file] { // a skipped case (as root) has no section: compare the others, never rewrite
			if !*update {
				compareSections(t, file, secs)
			}
			continue
		}
		got := strings.Join(secs, "\n")
		path := filepath.Join(outputDir, file)
		if *update {
			must(t, os.MkdirAll(outputDir, 0o755))
			must(t, os.WriteFile(path, []byte(got), 0o644))
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s has no golden file; run go test ./cmd/kravis -run TestGolden -update", file)
			continue
		}
		if string(raw) != got {
			t.Errorf("%s differs from its golden file (go test ./cmd/kravis -run TestGolden -update accepts the change):\n%s", file, cmp.Diff(strings.Split(string(raw), "\n"), strings.Split(got, "\n")))
		}
	}
	entries, err := os.ReadDir(outputDir)
	must(t, err)
	for _, en := range entries {
		if want[en.Name()] {
			continue
		}
		if *update {
			must(t, os.Remove(filepath.Join(outputDir, en.Name())))
		} else {
			t.Errorf("%s is a golden file no case writes any more; run go test ./cmd/kravis -run TestGolden -update", en.Name())
		}
	}
}

// typeIDSuffix is the random part of a TypeID, cursorValue a cursor, which
// embeds one.
var (
	typeIDSuffix = regexp.MustCompile(`\b([a-z]{2,3})_[0-9a-hjkmnp-tv-z]{26}\b`)
	logTime      = regexp.MustCompile(`(?m)^time=\S+`) // --verbose logs the wall clock
	cursorValue  = regexp.MustCompile(`"next_cursor":"[^"]*"`)
)

// goldenFile names the file of a case: its command, "kravis" for the root.
func goldenFile(tree map[string][]string, c contractCase) string {
	path, ok := commandOf(tree, c.Args)
	if !ok || path == "" {
		path = "kravis"
	}
	return strings.ReplaceAll(path, " ", "-") + ".golden"
}

// goldenSection renders a case: its command line as written, the exit code,
// stdout and stderr.
func goldenSection(e *env, v vars, c contractCase, r result) string {
	norm := func(s string) string {
		names := make([]string, 0, len(v))
		for k := range v {
			names = append(names, k)
		}
		sort.Slice(names, func(i, j int) bool { return len(v[names[i]]) > len(v[names[j]]) })
		for _, k := range names {
			if k == "ws" || v[k] == "" {
				continue
			}
			s = strings.ReplaceAll(s, v[k], "{"+k+"}")
		}
		for _, p := range []struct{ dir, name string }{{e.Workspace, "<workspace>"}, {e.Home, "<home>"}} {
			s = strings.ReplaceAll(s, p.dir, p.name)
			if real, err := filepath.EvalSymlinks(p.dir); err == nil {
				s = strings.ReplaceAll(s, real, p.name)
			}
		}
		s = logTime.ReplaceAllString(s, "time=<time>")
		s = typeIDSuffix.ReplaceAllString(s, "${1}_<id>")
		return cursorValue.ReplaceAllString(s, `"next_cursor":"<cursor>"`)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s: kravis %s\n", c.State, strings.Join(c.Args, " "))
	if c.Stdin != "" {
		fmt.Fprintf(&b, "stdin: %q\n", c.Stdin)
	}
	fmt.Fprintf(&b, "exit: %d\n--- stdout\n%s--- stderr\n%s", r.Code, norm(r.Stdout), norm(r.Stderr))
	return b.String()
}

// compareSections compares the sections of a case that finished with the same
// sections of the golden file, whatever else the file holds.
func compareSections(t *testing.T, file string, secs []string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(outputDir, file))
	if err != nil {
		t.Errorf("%s has no golden file; run go test ./cmd/kravis -run TestGolden -update", file)
		return
	}
	// The same command line can appear twice: key a section by its nth occurrence.
	golden, seen := map[string]string{}, map[string]int{}
	for _, sec := range strings.Split("\n"+string(raw), "\n=== ")[1:] {
		sec = "=== " + strings.TrimSuffix(sec, "\n")
		head, _, _ := strings.Cut(sec, "\n")
		seen[head]++
		golden[fmt.Sprintf("%s#%d", head, seen[head])] = sec
	}
	seen = map[string]int{}
	for _, sec := range secs {
		sec = strings.TrimSuffix(sec, "\n")
		head, _, _ := strings.Cut(sec, "\n")
		seen[head]++
		if want, ok := golden[fmt.Sprintf("%s#%d", head, seen[head])]; !ok {
			t.Errorf("%s has no section for %q; run go test ./cmd/kravis -run TestGolden -update", file, head)
		} else if want != sec {
			t.Errorf("%s differs from its golden file in %q:\n%s", file, head, cmp.Diff(strings.Split(want, "\n"), strings.Split(sec, "\n")))
		}
	}
}
