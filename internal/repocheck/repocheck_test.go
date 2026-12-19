// Package repocheck holds the checks that cover the whole repository, not one
// package: nothing personal in tracked files, and the inventory of the
// acceptance criteria and invariants in scope.
package repocheck

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// root returns the repository's top folder.
func root(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatalf("git rev-parse: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func trackedFiles(t *testing.T, top string) []string {
	t.Helper()
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = top
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files
}

// --- Nothing personal in the repository ---

var (
	homePath = regexp.MustCompile(`(?:/Users/|/home/)[A-Za-z0-9_.-]+|C:\\Users\\[A-Za-z0-9_.-]+`)
	email    = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,})`)
	okDomain = []string{"example.com", "example.org", "example.net"}
	// RFC 2606 reserves the .example TLD: no domain under it will ever be real.
	exampleTLD = ".example"
)

// personal lists what in text points at a real person or machine.
func personal(text string) []string {
	var found []string
	found = append(found, homePath.FindAllString(text, -1)...)
	for _, m := range email.FindAllStringSubmatch(text, -1) {
		if d := strings.ToLower(m[1]); !slices.Contains(okDomain, d) && !strings.HasSuffix(d, exampleTLD) {
			found = append(found, m[0])
		}
	}
	return found
}

func TestNothingPersonalInTrackedFiles(t *testing.T) {
	top := root(t)
	tracked := trackedFiles(t, top)
	for _, f := range tracked {
		if f == "THIRD_PARTY_NOTICES.md" {
			continue // other authors' license texts, with their addresses
		}
		if scene := strings.TrimSuffix(f, ".svg") + ".scene.yaml"; scene != f && slices.Contains(tracked, scene) {
			continue // rendered from the scene, checked instead; typing shows partial addresses
		}
		data, err := os.ReadFile(filepath.Join(top, f))
		if os.IsNotExist(err) {
			continue // staged for deletion
		}
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(data, 0) {
			continue // binary
		}
		for _, p := range personal(string(data)) {
			t.Errorf("%s: personal data %q", f, p)
		}
	}
}

func TestPersonalDetector(t *testing.T) {
	bad := []string{
		"see /Us" + "ers/alice/project",
		"in /ho" + "me/bob/.config",
		`C:\Us` + `ers\carol\Documents`,
		"write to alice@" + "gmail.com",
		"write to Bob@Example." + "co",
		"write to jim@dundermifflin." + "com",
		"write to jim@example" + ".examples",
	}
	for _, s := range bad {
		if len(personal(s)) == 0 {
			t.Errorf("%q should be flagged", s)
		}
	}
	good := []string{
		"ana@example.com, ben@example.org, cy@EXAMPLE.net",
		"michael.scott@dundermifflin.example, x@a.b.EXAMPLE",
		"~/.config/kravis and /Users/<name> and /home/<name>",
		"npm i @types/node and git@github",
	}
	for _, s := range good {
		if got := personal(s); len(got) != 0 {
			t.Errorf("%q should pass, flagged %v", s, got)
		}
	}
}

// --- Inventory of acceptance criteria and invariants ---

var (
	testFunc = regexp.MustCompile(`(?m)^func (Test\w+)\(`)
	modelID  = regexp.MustCompile(`(?m)^id: (\S+)\s*$`)
)

// readScope reads one ID per line, ignoring blanks and # comments.
func readScope(text string) []string {
	var ids []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			ids = append(ids, line)
		}
	}
	return ids
}

// inventoryProblems reports each in-scope ID, an acceptance criterion or an
// invariant, with no test naming it (WORKSPACE-AC-04 -> TestWORKSPACE_AC_04...,
// WORKSPACE-INV-07 -> TestWORKSPACE_INV_07...) or not in the model.
func inventoryProblems(scope, tests, model []string) []string {
	var problems []string
	for _, id := range scope {
		if !slices.Contains(model, id) {
			problems = append(problems, id+": not a guarantee of docs/ddd/model/guarantees/")
		}
		want := "Test" + strings.ReplaceAll(id, "-", "_")
		if !slices.ContainsFunc(tests, func(name string) bool { return strings.Contains(name, want) }) {
			problems = append(problems, id+": no test whose name contains "+want)
		}
	}
	return problems
}

func modelGuaranteeIDs(t *testing.T, top string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(top, "docs", "ddd", "model", "guarantees", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no guarantees found: %v", err)
	}
	var ids []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := modelID.FindSubmatch(data); m != nil {
			ids = append(ids, string(m[1]))
		}
	}
	return ids
}

func testNames(t *testing.T, top string) []string {
	t.Helper()
	var names []string
	for _, f := range trackedFiles(t, top) {
		if !strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(top, f))
		if err != nil {
			continue
		}
		for _, m := range testFunc.FindAllSubmatch(data, -1) {
			names = append(names, string(m[1]))
		}
	}
	return names
}

func TestAcceptanceCriteriaInventory(t *testing.T) {
	top := root(t)
	data, err := os.ReadFile("scope.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range inventoryProblems(readScope(string(data)), testNames(t, top), modelGuaranteeIDs(t, top)) {
		t.Error(p)
	}
}

func TestInventoryDetector(t *testing.T) {
	model := []string{"WORKSPACE-AC-04", "WORK-AC-01"}
	tests := []string{"TestWORKSPACE_AC_04_InitCreates", "TestOther"}

	if got := inventoryProblems([]string{"WORKSPACE-AC-04"}, tests, model); len(got) != 0 {
		t.Errorf("a covered, real ID passes, got %v", got)
	}
	if got := inventoryProblems([]string{"WORK-AC-01"}, tests, model); len(got) != 1 || !strings.Contains(got[0], "TestWORK_AC_01") {
		t.Errorf("an ID with no test fails, got %v", got)
	}
	if got := inventoryProblems([]string{"NOPE-AC-99"}, []string{"TestNOPE_AC_99"}, model); len(got) != 1 || !strings.Contains(got[0], "not a guarantee") {
		t.Errorf("an invented ID fails, got %v", got)
	}
	if got := readScope("# c\n\n WORK-AC-01 \nX-AC-02\n"); !slices.Equal(got, []string{"WORK-AC-01", "X-AC-02"}) {
		t.Errorf("readScope = %v", got)
	}
}

func TestInventoryDetectorTakesInvariants(t *testing.T) {
	model := []string{"WORKSPACE-INV-07", "WORKSPACE-INV-08"}
	tests := []string{"TestWORKSPACE_INV_07_IDNeverChanges"}

	if got := inventoryProblems([]string{"WORKSPACE-INV-07"}, tests, model); len(got) != 0 {
		t.Errorf("a covered, real invariant passes, got %v", got)
	}
	if got := inventoryProblems([]string{"WORKSPACE-INV-08"}, tests, model); len(got) != 1 || !strings.Contains(got[0], "TestWORKSPACE_INV_08") {
		t.Errorf("a listed invariant with no test fails, got %v", got)
	}
	if got := inventoryProblems([]string{"WORKSPACE-INV-99"}, []string{"TestWORKSPACE_INV_99"}, model); len(got) != 1 || !strings.Contains(got[0], "not a guarantee") {
		t.Errorf("an invented invariant fails, got %v", got)
	}
}

func TestModelIDsAreReadable(t *testing.T) {
	ids := modelGuaranteeIDs(t, root(t))
	for _, id := range []string{"WORK-AC-01", "WORKSPACE-INV-07"} {
		if !slices.Contains(ids, id) {
			t.Fatalf("%s missing from %v", id, ids)
		}
	}
}

// expectedScope is the scope so far: increment 1's 16 acceptance criteria
// and 35 invariants, then increment 2's deals, DEALS-AC-01 and
// DEALS-INV-01..05, then increment 3's projects and parents: WORK-AC-01,
// WORK-INV-01, -02, -06, -08, -09 and INTERACTIONS-INV-05, then increment
// 4's notes: INTERACTIONS-INV-10, then increment 5's reads: INTERACTIONS-AC-02, then text search: WORKSPACE-AC-14, then change filters and
// kravis changes: WORKSPACE-AC-15..18, then tags:
// WORKSPACE-AC-23..25 and WORKSPACE-INV-15, then stale lists: WORK-AC-03 and DEALS-AC-02,
// then the change log: WORKSPACE-AC-19..22 and WORKSPACE-INV-16..18, then recurring tasks: WORK-INV-10 and WORK-AC-04..08, then the repair of
// a gap in the change log: WORKSPACE-AC-26, then deal managers: DEALS-INV-06
// and DEALS-AC-03, then the daily report: WORK-AC-09 and -10, DEALS-AC-04 and
// WORKSPACE-AC-27, then inherited tags: WORKSPACE-INV-19 and WORKSPACE-AC-28..30,
// then tags in the directory and inherited tags worked out on read:
// DIRECTORY-INV-05 and WORKSPACE-AC-31.
func expectedScope() []string {
	var ids []string
	add := func(prefix string, from, to int, skip ...int) {
		for n := from; n <= to; n++ {
			if !slices.Contains(skip, n) {
				ids = append(ids, fmt.Sprintf("%s-%02d", prefix, n))
			}
		}
	}
	add("WORKSPACE-AC", 1, 31)
	add("IDENTITY-AC", 1, 1)
	add("INTERACTIONS-AC", 1, 2)
	add("WORK-AC", 1, 10)
	add("WORKSPACE-INV", 1, 19)
	add("IDENTITY-INV", 1, 6)
	add("DIRECTORY-INV", 1, 5)
	add("INTERACTIONS-INV", 1, 10)
	add("WORK-INV", 1, 10)
	add("DEALS-AC", 1, 4)
	add("DEALS-INV", 1, 6)
	return ids
}

func TestScopeIsExactlyTheIncrement(t *testing.T) {
	data, err := os.ReadFile("scope.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := readScope(string(data))
	want := expectedScope()
	if len(want) != 104 {
		t.Fatalf("the expected scope has %d IDs, want 48 criteria and 56 invariants", len(want))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("scope.txt differs from the increment's scope:\nmissing: %v\nextra: %v",
			slices.DeleteFunc(slices.Clone(want), func(id string) bool { return slices.Contains(got, id) }),
			slices.DeleteFunc(slices.Clone(got), func(id string) bool { return slices.Contains(want, id) }))
	}
}
