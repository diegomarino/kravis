package main

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/diegomarino/kravis/internal/storage"
	"github.com/diegomarino/kravis/internal/storage/s3test"
)

// The real bucket, read before TestMain drops every KRAVIS_* variable.
var (
	testBucket   = os.Getenv("KRAVIS_TEST_S3_BUCKET")
	testEndpoint = os.Getenv("KRAVIS_TEST_S3_ENDPOINT")
)

// bucketEnv is an env whose workspace is a bucket: KRAVIS_WORKSPACE is an
// s3:// URL, and every run opens the S3 connector from the environment, as
// the CLI does.
type bucketEnv struct {
	*env
	// advance lets more than a second pass on the bucket's clock.
	advance func()
	// conn opens a connector of its own on the bucket, as another process
	// would.
	conn func() storage.Connector
	// srv is the in-memory server, nil on a real bucket.
	srv *s3test.Server
}

// bucketKinds are the buckets a test runs on: the in-memory server always,
// and the real one when KRAVIS_TEST_S3_BUCKET is set.
var bucketKinds = []string{"fake", "tigris"}

func newBucketEnv(t *testing.T, kind string) *bucketEnv {
	t.Helper()
	e := &bucketEnv{env: newEnv(t)}
	var url, endpoint string
	switch kind {
	case "fake":
		srv := s3test.New(t)
		s3test.Credentials(t)
		url, endpoint, e.srv = "s3://bucket/ws", srv.URL, srv
		t.Setenv("KRAVIS_S3_PATH_STYLE", "true")
		e.advance = func() { srv.Advance(1100 * time.Millisecond) }
	default:
		if testBucket == "" || testEndpoint == "" {
			t.Skip("set KRAVIS_TEST_S3_BUCKET, KRAVIS_TEST_S3_ENDPOINT and the AWS credentials to run against a real bucket")
		}
		url, endpoint = "s3://"+testBucket+"/"+s3test.Prefix(), testEndpoint
		e.advance = func() { time.Sleep(1100 * time.Millisecond) }
	}
	t.Setenv("KRAVIS_WORKSPACE", url)
	t.Setenv("KRAVIS_S3_ENDPOINT", endpoint)
	e.conn = func() storage.Connector {
		c, err := storage.S3FromEnv(url)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if kind != "fake" {
		t.Cleanup(func() { emptyBucket(t, e.conn()) })
	}
	return e
}

// emptyBucket deletes every object of the workspace.
func emptyBucket(t *testing.T, c storage.Connector) {
	paths, err := c.List("")
	if err != nil {
		t.Error(err)
		return
	}
	for _, p := range paths {
		if _, tok, err := c.Get(p); err == nil {
			_ = c.Delete(p, tok)
		}
	}
}

// retrying runs a write and repeats it while it fails with
// VERSION_CONFLICT, as an agent does with a retryable error.
func (e *bucketEnv) retrying(args ...string) {
	e.t.Helper()
	for range 20 {
		r := e.run(args...)
		if r.Code == 0 {
			return
		}
		if !strings.Contains(r.Stderr, "VERSION_CONFLICT") {
			e.t.Errorf("%v: code %d, stderr %q", args, r.Code, r.Stderr)
			return
		}
	}
	e.t.Errorf("%v: still VERSION_CONFLICT after 20 runs", args)
}

// Two writers, each with its own connector, update different fields of
// one task 50 times each: no change is lost, and the version is 101.
func TestS3NoLostUpdates(t *testing.T) {
	for _, kind := range bucketKinds {
		t.Run(kind, func(t *testing.T) {
			e := newBucketEnv(t, kind)
			e.mustInit()
			id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "t-0"))["id"].(string)
			var wg sync.WaitGroup
			for _, field := range []string{"title", "due"} {
				wg.Go(func() {
					for i := range 50 {
						v := fmt.Sprintf("t-%d", i+1)
						if field == "due" {
							v = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format(time.DateOnly)
						}
						e.retrying("task", "update", id, "--"+field, v)
					}
				})
			}
			wg.Wait()
			got := data(t, e.ok("task", "get", id, "--full"))
			if got["version"] != 101.0 || got["title"] != "t-50" || got["due"] != "2027-02-19" {
				t.Fatalf("version %v, title %v, due %v; want 101, t-50, 2027-02-19", got["version"], got["title"], got["due"])
			}
		})
	}
}

// Four writers create 25 tasks each: the workspace holds exactly 100.
func TestS3ConcurrentTaskCreates(t *testing.T) {
	for _, kind := range bucketKinds {
		t.Run(kind, func(t *testing.T) {
			e := newBucketEnv(t, kind)
			e.mustInit()
			var wg sync.WaitGroup
			for g := range 4 {
				wg.Go(func() {
					for i := range 25 {
						e.retrying("task", "create", "--assignee", userID, "--title", fmt.Sprintf("task %d-%d", g, i))
					}
				})
			}
			wg.Wait()
			if n := len(e.ok("task", "list", "--limit", "0")["data"].([]any)); n != 100 {
				t.Fatalf("%d tasks, want 100", n)
			}
		})
	}
}

// A person deleted and created again with the same email more than a second
// later keeps the new deduplication key, and check is clean.
func TestS3DeleteAndRecreate(t *testing.T) {
	for _, kind := range bucketKinds {
		t.Run(kind, func(t *testing.T) {
			e := newBucketEnv(t, kind)
			e.mustInit()
			args := []string{"person", "create", "--name", "Elena Ruiz", "--email", "elena@example.com"}
			id := data(t, e.ok(args...))["id"].(string)
			keys, _ := e.conn().List("keys/person-email/")
			if len(keys) != 1 {
				t.Fatalf("keys %v", keys)
			}
			_, old, _ := e.conn().Get(keys[0])
			e.ok("person", "delete", id)
			e.advance()
			if again := data(t, e.ok(args...))["id"]; again != id {
				t.Fatalf("recreated as %v, want %s", again, id)
			}
			// The old key's token no longer deletes the new key.
			if err := e.conn().Delete(keys[0], old); err == nil {
				t.Fatal("the deleted person's key token removed the new key")
			}
			if r := e.run("check"); r.Code != 0 || strings.TrimSpace(r.Stdout) != `{"data":[]}` {
				t.Fatalf("check: code %d, %s %s", r.Code, r.Stdout, r.Stderr)
			}
		})
	}
}

// A workspace made in a folder and copied as it is into a bucket reads
// the same.
func TestS3FolderCopiedToBucket(t *testing.T) {
	for _, kind := range bucketKinds {
		t.Run(kind, func(t *testing.T) {
			e := newBucketEnv(t, kind)
			url := os.Getenv("KRAVIS_WORKSPACE")
			t.Setenv("KRAVIS_WORKSPACE", e.Workspace)
			e.mustInit()
			e.ok("person", "create", "--name", "Elena Ruiz", "--email", "elena@example.com")
			e.ok("organization", "create", "--name", "Norte Example", "--domain", "norte.example")
			for i := range 3 {
				e.ok("task", "create", "--assignee", userID, "--title", fmt.Sprintf("Call Elena %d", i))
			}
			reads := [][]string{{"task", "list", "--limit", "0"}, {"search", "elena", "--limit", "0"}, {"check"},
				{"task", "list", "--updated-since", "1d", "--updated-by", userID, "--limit", "0"}, {"changes", "--since", "1d", "--limit", "0"}}
			var want []string
			for _, args := range reads {
				want = append(want, e.run(args...).Stdout)
			}

			c := e.conn()
			err := filepath.WalkDir(e.Workspace, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(e.Workspace, p)
				body, err := os.ReadFile(p)
				if err == nil {
					_, err = c.Create(filepath.ToSlash(rel), body)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("KRAVIS_WORKSPACE", url)
			for i, args := range reads {
				if got := e.run(args...).Stdout; got != want[i] {
					t.Errorf("%v on the bucket:\n%s\nin the folder:\n%s", args, got, want[i])
				}
			}
		})
	}
}

// init in a folder that refuses hard links, as a bucket mount does, fails
// with a hint and leaves nothing behind.
func TestInitOnAFolderWithoutHardLinks(t *testing.T) {
	e := newEnv(t)
	l := storage.NewLocal(e.Workspace)
	l.Link = func(oldname, newname string) error {
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: syscall.EPERM}
	}
	e.Connector = l
	before := e.Files()
	eo := wantError(t, e.init(), "STORAGE_UNAVAILABLE", 5)
	if hint, _ := eo["hint"].(string); !strings.Contains(hint, "no hard links") || !strings.Contains(hint, "KRAVIS_WORKSPACE=s3://") {
		t.Errorf("hint %q", hint)
	}
	after := e.Files()
	for k := range after {
		if _, ok := before[k]; !ok && strings.HasPrefix(k, "ws:") {
			t.Errorf("init left %s", k)
		}
	}
}

// --verbose never shows the access key or the secret.
func TestS3VerboseKeepsSecrets(t *testing.T) {
	e := newBucketEnv(t, "fake")
	const id, secret = "AKIAVERYPRIVATEID", "very-private-secret"
	t.Setenv("AWS_ACCESS_KEY_ID", id)
	t.Setenv("AWS_SECRET_ACCESS_KEY", secret)
	var out []string
	for _, args := range [][]string{
		{"init", "--timezone", tz, "--organization", orgName, "--user", userKey, "--verbose"},
		{"task", "create", "--assignee", userID, "--title", "Call Elena", "--verbose"},
		{"task", "list", "--verbose"},
		{"task", "get", "tk_nope", "--verbose"},
	} {
		r := e.run(args...)
		out = append(out, r.Stdout, r.Stderr)
	}
	all := strings.Join(out, "\n")
	if !strings.Contains(all, "s3://bucket/ws") {
		t.Fatalf("the verbose log names no workspace: %s", all)
	}
	if strings.Contains(all, id) || strings.Contains(all, secret) {
		t.Fatalf("a credential leaked: %s", all)
	}
}

// An s3:// workspace is never searched for upwards, and a bad option fails
// before any request.
func TestS3WorkspaceResolution(t *testing.T) {
	e := newBucketEnv(t, "fake")
	r := e.run("task", "list")
	eo := wantError(t, r, "STORAGE_UNAVAILABLE", 5)
	if !strings.Contains(eo["message"].(string), "kravis.json") {
		t.Errorf("message %q", eo["message"])
	}
	t.Setenv("KRAVIS_S3_TIMEOUT", "soon")
	wantError(t, e.run("task", "list"), "STORAGE_UNAVAILABLE", 5)
}

// The task list of 1,000 tasks, timed: the target is under 3 s from the
// bucket's region. Only the real bucket gives a meaningful time.
func TestS3ListThousandTasks(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	for _, kind := range bucketKinds {
		t.Run(kind, func(t *testing.T) {
			e := newBucketEnv(t, kind)
			url := os.Getenv("KRAVIS_WORKSPACE")
			t.Setenv("KRAVIS_WORKSPACE", e.Workspace)
			e.mustInit()
			// One task made by the CLI is the template of the other 999.
			id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "Template"))["id"].(string)
			local := storage.NewLocal(e.Workspace)
			paths, _ := local.List("")
			var files [][2]string
			for _, p := range paths {
				b, _, _ := local.Get(p)
				files = append(files, [2]string{p, string(b)})
				if strings.Contains(p, id) {
					for i := range 999 {
						clone := fmt.Sprintf("%s%04d", id[:len(id)-4], i)
						files = append(files, [2]string{strings.ReplaceAll(p, id, clone), strings.ReplaceAll(string(b), id, clone)})
					}
				}
			}
			c := e.conn()
			var wg sync.WaitGroup
			sem := make(chan struct{}, 32)
			for _, f := range files {
				sem <- struct{}{}
				wg.Go(func() {
					defer func() { <-sem }()
					if _, err := c.Create(f[0], []byte(f[1])); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			t.Setenv("KRAVIS_WORKSPACE", url)
			start := time.Now()
			list := e.ok("task", "list", "--limit", "0")["data"].([]any)
			took := time.Since(start)
			t.Logf("%s: task list of %d tasks took %v", kind, len(list), took)
			if len(list) != 1000 {
				t.Fatalf("%d tasks, want 1000", len(list))
			}
			if kind == "tigris" && took > 3*time.Second {
				t.Errorf("task list took %v, the target is under 3s", took)
			}
		})
	}
}

// A write to a Global bucket warns with GLOBAL_BUCKET; a read does not
// check, and a bucket of one region gives no warning.
func TestS3GlobalBucketWarns(t *testing.T) {
	for _, tc := range []struct{ kind, location string }{{"fake", "global"}, {"fake", "fra"}, {"fake", ""}, {"tigris", "global"}} {
		t.Run(tc.kind+"-"+tc.location, func(t *testing.T) {
			e := newBucketEnv(t, tc.kind)
			if e.srv != nil {
				e.srv.Location = tc.location
			}
			want := []string(nil)
			if tc.location == "global" {
				want = []string{"GLOBAL_BUCKET"}
			}
			r := e.init()
			if r.Code != 0 {
				t.Fatalf("init: %d %s", r.Code, r.Stderr)
			}
			if got := warningCodes(r.JSON(t)); !slices.Equal(got, want) {
				t.Errorf("init warnings %v, want %v", got, want)
			}
			if got := warningCodes(e.ok("task", "create", "--assignee", userID, "--title", "Call Elena")); !slices.Equal(got, want) {
				t.Errorf("task create warnings %v, want %v", got, want)
			}
			if got := warningCodes(e.ok("task", "list")); got != nil {
				t.Errorf("task list warnings %v: a read does not check", got)
			}
		})
	}
}

// An update of a workspace on a mounted bucket fails before it writes, and
// the hint names the s3:// URL the mount shows.
func TestWriteOnABucketMountProposesTheBucket(t *testing.T) {
	e := newEnv(t)
	e.mustInit()
	id := data(t, e.ok("task", "create", "--assignee", userID, "--title", "Call Elena"))["id"].(string)
	l := storage.NewLocal(e.Workspace)
	l.Mount = &storage.MountError{URL: "s3://team-crm/acme"}
	e.Connector = l
	if got := data(t, e.ok("task", "get", id))["title"]; got != "Call Elena" {
		t.Fatalf("a read on the mount: %v", got)
	}
	for _, args := range [][]string{
		{"task", "update", id, "--title", "Call Elena today"},
		{"task", "create", "--assignee", userID, "--title", "Another"},
		{"task", "delete", id},
	} {
		eo := e.refused("STORAGE_UNAVAILABLE", 5, args...)
		if hint, _ := eo["hint"].(string); !strings.Contains(hint, "KRAVIS_WORKSPACE=s3://team-crm/acme") {
			t.Errorf("%v: hint %q", args, hint)
		}
	}
}

// Credentials the bucket refuses: the error says so, is not retryable, and
// leaks neither key; a server error stays retryable.
func TestS3RefusedCredentials(t *testing.T) {
	e := newEnv(t)
	var status atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte("<Error><Code>InvalidAccessKeyId</Code><Message>The access key ID you provided does not exist in our records.</Message></Error>"))
	}))
	defer srv.Close()
	const id, secret = "AKIAVERYPRIVATEID", "very-private-secret"
	t.Setenv("AWS_ACCESS_KEY_ID", id)
	t.Setenv("AWS_SECRET_ACCESS_KEY", secret)
	t.Setenv("AWS_REGION", "auto")
	t.Setenv("KRAVIS_WORKSPACE", "s3://bucket/ws")
	t.Setenv("KRAVIS_S3_ENDPOINT", srv.URL)
	t.Setenv("KRAVIS_S3_PATH_STYLE", "true")
	for _, tc := range []struct {
		status    int32
		retryable bool
		hint      string
	}{{403, false, "AWS_ACCESS_KEY_ID"}, {401, false, "AWS_ACCESS_KEY_ID"}, {400, true, "KRAVIS_S3_ENDPOINT"}} {
		status.Store(tc.status)
		r := e.run("task", "list", "--verbose")
		if strings.Contains(r.Stdout+r.Stderr, id) || strings.Contains(r.Stdout+r.Stderr, secret) {
			t.Fatalf("%d: a credential leaked: %s", tc.status, r.Stderr)
		}
		var eo map[string]any
		for line := range strings.Lines(r.Stderr) {
			if strings.HasPrefix(line, `{"error"`) {
				eo = decodeObject(t, line)["error"].(map[string]any)
			}
		}
		if eo == nil || r.Code != 5 || eo["code"] != "STORAGE_UNAVAILABLE" || eo["retryable"] != tc.retryable || !strings.Contains(eo["hint"].(string), tc.hint) {
			t.Errorf("%d: exit %d, %v", tc.status, r.Code, eo)
		}
	}
}
