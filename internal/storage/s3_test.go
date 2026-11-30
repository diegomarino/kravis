package storage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/diegomarino/kravis/internal/storage/s3test"
)

// s3Bucket is an S3 connector under test and how to let a second pass on
// its server's clock.
type s3Bucket struct {
	c       *S3
	advance func()
}

// fakeS3 is the S3 connector on an in-memory server.
func fakeS3(t *testing.T) s3Bucket {
	srv := s3test.New(t)
	s3test.Credentials(t)
	c, err := NewS3("s3://bucket/ws", S3Options{Endpoint: srv.URL, PathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	return s3Bucket{c, func() { srv.Advance(1100 * time.Millisecond) }}
}

// tigrisS3 is the S3 connector on the real bucket of KRAVIS_TEST_S3_BUCKET
// and KRAVIS_TEST_S3_ENDPOINT, under a prefix of its own that is emptied at
// the end. It skips the test when they are not set.
func tigrisS3(t *testing.T) s3Bucket {
	bucket, endpoint := os.Getenv("KRAVIS_TEST_S3_BUCKET"), os.Getenv("KRAVIS_TEST_S3_ENDPOINT")
	if bucket == "" || endpoint == "" {
		t.Skip("set KRAVIS_TEST_S3_BUCKET, KRAVIS_TEST_S3_ENDPOINT and the AWS credentials to run against a real bucket")
	}
	c, err := NewS3("s3://"+bucket+"/"+s3test.Prefix(), S3Options{Endpoint: endpoint})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { EmptyS3(t, c) })
	return s3Bucket{c, func() { time.Sleep(1100 * time.Millisecond) }}
}

// EmptyS3 deletes every object under the connector's prefix.
func EmptyS3(t testing.TB, c *S3) {
	paths, err := c.List("")
	if err != nil {
		t.Error(err)
	}
	for _, p := range paths {
		if _, err := c.client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: &c.bucket, Key: aws.String(c.key(p))}); err != nil {
			t.Error(err)
		}
	}
}

func s3Buckets(t *testing.T) map[string]func(*testing.T) s3Bucket {
	return map[string]func(*testing.T) s3Bucket{"fake": fakeS3, "tigris": tigrisS3}
}

func TestS3Contract(t *testing.T) {
	for name, open := range s3Buckets(t) {
		t.Run(name, func(t *testing.T) { contract(t, open(t).c) })
	}
}

func TestParseS3URL(t *testing.T) {
	for in, want := range map[string][2]string{
		"s3://b/ws":       {"b", "ws"},
		"s3://b/a/b/":     {"b", "a/b"},
		"s3://b":          {"b", ""},
		"s3://b/":         {"b", ""},
		"s3:///x":         {"", ""},
		"/home/ws":        {"", ""},
		"https://b.s3/ws": {"", ""},
	} {
		b, p, ok := ParseS3URL(in)
		if ok != (want[0] != "") || (ok && (b != want[0] || p != want[1])) {
			t.Errorf("%q = %q, %q, %v", in, b, p, ok)
		}
	}
}

func TestS3OptionsFromEnv(t *testing.T) {
	env := map[string]string{"KRAVIS_S3_ENDPOINT": "https://t3.storage.dev", "KRAVIS_S3_PATH_STYLE": "true", "KRAVIS_S3_CONCURRENCY": "4", "KRAVIS_S3_TIMEOUT": "3s"}
	o, err := S3OptionsFromEnv(func(k string) string { return env[k] })
	if err != nil || o != (S3Options{"https://t3.storage.dev", true, 4, 3 * time.Second}) {
		t.Fatalf("%+v, %v", o, err)
	}
	for k, v := range map[string]string{"KRAVIS_S3_PATH_STYLE": "maybe", "KRAVIS_S3_CONCURRENCY": "0", "KRAVIS_S3_TIMEOUT": "soon"} {
		if _, err := S3OptionsFromEnv(func(n string) string { return map[string]string{k: v}[n] }); err == nil {
			t.Errorf("%s=%s: want an error", k, v)
		}
	}
}

// TestS3TokenChangesOnEveryWrite: the same bytes written again more than a
// second later give a new token, and the old one no longer replaces or
// deletes.
func TestS3TokenChangesOnEveryWrite(t *testing.T) {
	for name, open := range s3Buckets(t) {
		t.Run(name, func(t *testing.T) {
			b := open(t)
			const p = "records/x.json"
			first, err := b.c.Create(p, []byte("same"))
			if err != nil {
				t.Fatal(err)
			}
			b.advance()
			second, err := b.c.Replace(p, []byte("same"), first)
			if err != nil {
				t.Fatal(err)
			}
			b.advance()
			third, err := b.c.Replace(p, []byte("same"), second)
			if err != nil {
				t.Fatal(err)
			}
			if first == second || second == third {
				t.Fatalf("tokens %q, %q, %q: each write must give a new one", first, second, third)
			}
			if _, got, _ := b.c.Get(p); got != third {
				t.Fatalf("get gives %q, the last write gave %q", got, third)
			}
			if _, err := b.c.Replace(p, []byte("same"), second); !errors.Is(err, ErrTokenMismatch) {
				t.Fatalf("replace with an old token: %v", err)
			}
			if err := b.c.Delete(p, second); !errors.Is(err, ErrTokenMismatch) {
				t.Fatalf("delete with an old token: %v", err)
			}
		})
	}
}

// TestS3ConcurrentCreates: of 100 creates of one path from 4 goroutines,
// exactly one wins.
func TestS3ConcurrentCreates(t *testing.T) {
	for name, open := range s3Buckets(t) {
		t.Run(name, func(t *testing.T) {
			c := open(t).c
			var won, exists atomic.Int32
			var wg sync.WaitGroup
			for g := range 4 {
				wg.Go(func() {
					for i := range 25 {
						_, err := c.Create("records/race.json", []byte(strconv.Itoa(g*100+i)))
						switch {
						case err == nil:
							won.Add(1)
						case errors.Is(err, ErrExists):
							exists.Add(1)
						default:
							t.Error(err)
						}
					}
				})
			}
			wg.Wait()
			if won.Load() != 1 || exists.Load() != 99 {
				t.Fatalf("%d creates won and %d found it existing; want 1 and 99", won.Load(), exists.Load())
			}
		})
	}
}

func TestS3ListPagesAndSkipsMarkers(t *testing.T) {
	srv := s3test.New(t)
	srv.PageSize = 2
	s3test.Credentials(t)
	c, err := NewS3("s3://bucket/ws/", S3Options{Endpoint: srv.URL, PathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"ws/records/", "ws/records/b.json", "ws/records/a.json", "ws/records/.a.json.tmp-1", "ws/records/c.md", "ws/keys/k.json", "other/records/x.json", "wsx/records/y.json"} {
		srv.Put("bucket", k, []byte("x"))
	}
	got, err := c.List("records/")
	if want := []string{"records/a.json", "records/b.json", "records/c.md"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("list = %v, %v; want %v", got, err, want)
	}
	objs := (&Store{c: c}).GetMany(got)
	for i, o := range objs {
		if o.Path != got[i] || string(o.Data) != "x" || o.Err != nil || o.Token == "" {
			t.Errorf("GetMany[%d] = %+v", i, o)
		}
	}
	if _, err := c.List("../"); err == nil {
		t.Error("list ../: want an error")
	}
}

// TestS3ErrorMapping: each status maps to the contract's error, and a
// failed condition (412) or a conflicting write (409) is never retried.
func TestS3ErrorMapping(t *testing.T) {
	var code atomic.Int32
	var mu sync.Mutex
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.Method]++
		mu.Unlock()
		if r.Method == http.MethodHead && r.Header.Get("If-Match") == "" {
			// The object is there, at the token the test holds: delete's
			// HEAD passes and its DELETE meets the status.
			w.Header().Set("ETag", `"etag"`)
			w.Header().Set("Last-Modified", time.Unix(1, 0).UTC().Format(http.TimeFormat))
			return
		}
		w.WriteHeader(int(code.Load()))
	}))
	defer srv.Close()
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(srv.URL), Region: "auto", UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider("AKIAFAKEKEY", "fake-secret", ""),
		Retryer:     retry.AddWithMaxBackoffDelay(retryer(), time.Millisecond),
	})
	c := newS3(client, "bucket", "ws", 0)
	tok := makeToken(`"etag"`, time.Unix(1, 0))
	ops := map[string]func() error{
		"get":     func() error { _, _, err := c.Get("a.json"); return err },
		"create":  func() error { _, err := c.Create("a.json", nil); return err },
		"replace": func() error { _, err := c.Replace("a.json", nil, tok); return err },
		"delete":  func() error { return c.Delete("a.json", tok) },
		"list":    func() error { _, err := c.List(""); return err },
	}
	want := map[int]map[string]error{
		404: {"get": ErrNotFound, "create": ErrNotFound, "replace": ErrNotFound, "delete": ErrNotFound, "list": ErrUnavailable},
		409: {"get": ErrUnavailable, "create": ErrExists, "replace": ErrTokenMismatch, "delete": ErrTokenMismatch, "list": ErrUnavailable},
		412: {"get": ErrUnavailable, "create": ErrExists, "replace": ErrTokenMismatch, "delete": ErrTokenMismatch, "list": ErrUnavailable},
		403: {"get": ErrUnavailable, "create": ErrUnavailable, "replace": ErrUnavailable, "delete": ErrUnavailable, "list": ErrUnavailable},
		500: {"get": ErrUnavailable, "create": ErrUnavailable, "replace": ErrUnavailable, "delete": ErrUnavailable, "list": ErrUnavailable},
	}
	for status, byOp := range want {
		code.Store(int32(status))
		for op, wantErr := range byOp {
			mu.Lock()
			clear(calls)
			mu.Unlock()
			if err := ops[op](); !errors.Is(err, wantErr) {
				t.Errorf("%d %s: %v, want %v", status, op, err, wantErr)
			}
			mu.Lock()
			writes := calls[http.MethodPut] + calls[http.MethodDelete]
			mu.Unlock()
			switch {
			case (status == 409 || status == 412) && op != "get" && op != "list" && writes != 1:
				t.Errorf("%d %s: %d write requests; a failed condition is never retried", status, op, writes)
			case status == 500 && op != "get" && op != "list" && writes < 2:
				t.Errorf("%d %s: %d write requests; a 5xx is retried", status, op, writes)
			}
		}
	}
	// A token from another connector is a mismatch, not a request.
	code.Store(200)
	if _, err := c.Replace("a.json", nil, "not-an-s3-token"); !errors.Is(err, ErrTokenMismatch) {
		t.Errorf("replace with a foreign token: %v", err)
	}
}

// A token whose time is the PUT's Date, because the HEAD after the PUT
// failed, still replaces and deletes: the check is If-Unmodified-Since's,
// not equality.
func TestS3TokenFromDateStillDeletes(t *testing.T) {
	srv := s3test.New(t)
	s3test.Credentials(t)
	c, err := NewS3("s3://bucket/ws", S3Options{Endpoint: srv.URL, PathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	srv.FailHeadIfMatch = true
	tok, err := c.Create("a.json", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if tok, err = c.Replace("a.json", []byte("y"), tok); err != nil {
		t.Fatalf("replace with the token of a create: %v", err)
	}
	if err := c.Delete("a.json", tok); err != nil {
		t.Fatalf("delete with the token of a replace: %v", err)
	}
}

// Deleting right away with the token a write returned works, on every
// bucket.
func TestS3DeleteWithTheTokenOfAWrite(t *testing.T) {
	for name, open := range s3Buckets(t) {
		t.Run(name, func(t *testing.T) {
			c := open(t).c
			for i := range 5 {
				p := "records/now-" + strconv.Itoa(i) + ".json"
				tok, err := c.Create(p, []byte("x"))
				if err != nil {
					t.Fatal(err)
				}
				if err := c.Delete(p, tok); err != nil {
					t.Fatalf("delete with the token of create: %v", err)
				}
				if tok, err = c.Create(p, []byte("x")); err == nil {
					tok, err = c.Replace(p, []byte("y"), tok)
				}
				if err == nil {
					err = c.Delete(p, tok)
				}
				if err != nil {
					t.Fatalf("create, replace and delete: %v", err)
				}
			}
		})
	}
}
