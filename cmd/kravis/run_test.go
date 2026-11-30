package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/diegomarino/kravis/internal/storage"
)

func TestHelperIsolatesTheEnvironment(t *testing.T) {
	t.Setenv("KRAVIS_ACTOR", "us_someone") // would leak without the helper
	e := newEnv(t)

	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		got := os.Getenv(k)
		if !strings.HasPrefix(got, e.Home) {
			t.Errorf("%s = %q, want it under the throwaway home %q", k, got, e.Home)
		}
		if realHome != "" && strings.HasPrefix(got, realHome) {
			t.Errorf("%s = %q reaches the real home", k, got)
		}
	}
	if v, ok := os.LookupEnv("KRAVIS_ACTOR"); ok {
		t.Errorf("KRAVIS_ACTOR leaked: %q", v)
	}
	if wd, _ := os.Getwd(); !samePath(wd, e.Workspace) {
		t.Errorf("working folder = %q, want the workspace %q", wd, e.Workspace)
	}
}

func samePath(a, b string) bool {
	ra, _ := filepath.EvalSymlinks(a)
	rb, _ := filepath.EvalSymlinks(b)
	return ra == rb
}

func TestPoisonedHomeRefusesAccess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folder permissions do not apply")
	}
	// No newEnv: this is what a test that forgets the helper would see.
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadDir(home); err == nil {
		t.Fatalf("the process HOME %q must be unreadable in tests", home)
	}
}

func TestRunsOnAnInjectedConnector(t *testing.T) {
	e := newEnv(t)
	e.Connector = storage.NewMemory()
	if r := e.run("--version"); r.Code != 0 {
		t.Fatalf("code %d, stderr %q", r.Code, r.Stderr)
	}
	if c, _ := defaultDeps().connect(e.Workspace); c == nil {
		t.Fatal("no connector")
	} else if _, ok := c.(*storage.Local); !ok {
		t.Fatal("the CLI runs on the local filesystem by default")
	}
	if c, err := defaultDeps().connect("s3://bucket/ws"); err != nil {
		t.Fatal(err)
	} else if _, ok := c.(*storage.S3); !ok {
		t.Fatal("an s3:// workspace runs on the S3 connector")
	}
}

func TestVersionIsJSON(t *testing.T) {
	e := newEnv(t)
	r := e.run("--version")
	if r.Code != 0 || r.Stderr != "" {
		t.Fatalf("code %d, stderr %q", r.Code, r.Stderr)
	}
	data, _ := r.JSON(t)["data"].(map[string]any)
	if data["version"] != "dev" {
		t.Fatalf("version = %v, want dev", data["version"])
	}
}

func TestUsageErrorsAreJSONOnStderr(t *testing.T) {
	e := newEnv(t)
	for _, tt := range []struct {
		args []string
		code string
	}{
		{[]string{"nope"}, "INVALID_VALUE"},
		{[]string{"--nope"}, "UNKNOWN_FIELD"},
	} {
		r := e.run(tt.args...)
		if r.Code != 2 || r.Stdout != "" {
			t.Fatalf("%v: code %d, stdout %q", tt.args, r.Code, r.Stdout)
		}
		errObj, _ := r.ErrorJSON(t)["error"].(map[string]any)
		if errObj["code"] != tt.code {
			t.Errorf("%v: code = %v, want %s", tt.args, errObj["code"], tt.code)
		}
	}
}

func TestHelpIsTextAndBareRunIsJSON(t *testing.T) {
	e := newEnv(t)
	r := e.run("--help")
	if r.Code != 0 || !strings.Contains(r.Stdout, "kravis") {
		t.Errorf("--help: code %d, stdout %q", r.Code, r.Stdout)
	}
	r = e.run()
	if r.Code != 2 || r.Stdout != "" {
		t.Fatalf("bare run: code %d, stdout %q", r.Code, r.Stdout)
	}
	if errObj, _ := r.ErrorJSON(t)["error"].(map[string]any); errObj["code"] != "INVALID_VALUE" {
		t.Errorf("bare run error = %v", errObj)
	}
}

// TestSmokeBinary builds the real binary and runs it once.
func TestSmokeBinary(t *testing.T) {
	pkgDir, err := os.Getwd() // the package folder, before newEnv leaves it
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	bin := filepath.Join(t.TempDir(), "kravis")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-buildvcs=false", "-o", bin, ".")
	build.Env = append(os.Environ(), goEnv...)
	build.Dir = pkgDir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "--version")
	cmd.Dir = e.Workspace
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeObject(t, string(out)); got["data"] == nil {
		t.Fatalf("got %s", out)
	}
}

func TestVersionOf(t *testing.T) {
	info := func(v string) *debug.BuildInfo { return &debug.BuildInfo{Main: debug.Module{Version: v}} }
	for _, tt := range []struct {
		name     string
		injected string
		info     *debug.BuildInfo
		ok       bool
		want     string
	}{
		{"injected wins", "0.2.0", info("v9.9.9"), true, "0.2.0"},
		{"injected with a v", "v0.2.0", nil, false, "0.2.0"},
		{"go install at a tag", "dev", info("v0.1.0"), true, "0.1.0"},
		{"empty injected", "", info("v0.1.0"), true, "0.1.0"},
		{"go build in a checkout", "dev", info("(devel)"), true, "dev"},
		{"no build info", "dev", nil, false, "dev"},
		{"empty module version", "dev", info(""), true, "dev"},
	} {
		if got := versionOf(tt.injected, tt.info, tt.ok); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}
