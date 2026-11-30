package storage

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/diegomarino/kravis/internal/storage/s3test"
)

// lossy returns a connector on the fake bucket whose first PUT to a path
// containing match is applied by the bucket but never answered: the
// connection closes, and the SDK's retryer sends the same PUT again. With
// rival, that first PUT never lands: another writer puts the same bytes
// instead, without this call's metadata.
func lossy(t *testing.T, match string, rival bool) (*S3, *atomic.Int32) {
	t.Helper()
	srv := s3test.New(t)
	s3test.Credentials(t)
	var dropped, puts atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, match) {
			puts.Add(1)
			if dropped.CompareAndSwap(0, 1) {
				if rival {
					for k := range r.Header {
						if strings.HasPrefix(strings.ToLower(k), "x-amz-meta-") {
							r.Header.Del(k)
						}
					}
				}
				srv.Config.Handler.ServeHTTP(httptest.NewRecorder(), r) // the write lands
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close() // the response is lost
				return
			}
		}
		srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	c, err := NewS3("s3://bucket/ws", S3Options{Endpoint: proxy.URL, PathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	return c, &puts
}

// lossyOn is a second connector on base's bucket whose first PUT to a path
// containing match is applied but never answered.
func lossyOn(t *testing.T, base *S3, match string) (*S3, *atomic.Int32) {
	t.Helper()
	var dropped, puts atomic.Int32
	target := *base.client.Options().BaseEndpoint
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, err := http.NewRequest(r.Method, target+r.URL.RequestURI(), r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		req.Header = r.Header.Clone()
		req.ContentLength = r.ContentLength
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, match) {
			puts.Add(1)
			if dropped.CompareAndSwap(0, 1) {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close() // the write landed; its response is lost
				return
			}
		}
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(proxy.Close)
	c, err := NewS3("s3://bucket/ws", S3Options{Endpoint: proxy.URL, PathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	return c, &puts
}

// A create whose response is lost, and which fails its condition against
// itself when sent again, succeeds: its sidecar stays and it leaves one event.
func TestS3CreateLostResponse(t *testing.T) {
	c, puts := lossy(t, "tk_a.json", false)
	s := NewStore(c, clock())
	rec := &testTask{Title: "a", Status: "todo"}
	rec.ID = "tk_a"
	rec.Text = text("the long text")
	id, existing, err := Create(s, rec, "us_ana", taskPath, nil)
	if err != nil || id != "tk_a" || existing {
		t.Fatalf("create = %q, %v, %v; want tk_a, false, nil", id, existing, err)
	}
	if puts.Load() < 2 {
		t.Fatalf("the record's PUT was sent %d times; want it sent again", puts.Load())
	}
	if got, err := s.Text(taskPath("tk_a")); err != nil || got != "the long text" {
		t.Fatalf("sidecar = %q, %v; want the text kept", got, err)
	}
	if events, _ := c.List("events/"); len(events) != 1 {
		t.Fatalf("events = %v; want one create event", events)
	}
	if missed := s.MissedEvents(); len(missed) != 0 {
		t.Fatalf("missed events = %v", missed)
	}
}

// An update whose response is lost, and which fails its condition against
// itself when sent again, reports the new version and leaves one event.
func TestS3UpdateLostResponse(t *testing.T) {
	c, _ := lossy(t, "NEVER", false)
	rec := &testTask{Title: "a", Status: "todo"}
	rec.ID = "tk_b"
	if _, _, err := Create(NewStore(c, clock()), rec, "us_ana", taskPath, nil); err != nil {
		t.Fatal(err)
	}
	c2, puts := lossyOn(t, c, "records/tasks")
	s := NewStore(c2, clock())
	seen := 0
	got, err := Update(s, taskPath("tk_b"), "us_ana", func(r *testTask) error { seen = r.Version; r.Title = "b"; return nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if puts.Load() < 2 {
		t.Fatalf("the record's PUT was sent %d times; want it sent again", puts.Load())
	}
	// The CLI says "unchanged" when the version is the one apply last saw.
	if got.Version != 2 || seen != 1 || got.Title != "b" {
		t.Fatalf("update = version %d, title %q, apply last saw version %d; want 2, b, 1", got.Version, got.Title, seen)
	}
	if events, _ := c2.List("events/"); len(events) != 2 {
		t.Fatalf("events = %v; want the create and one update", events)
	}
	if missed := s.MissedEvents(); len(missed) != 0 {
		t.Fatalf("missed events = %v", missed)
	}
}

// A retried create that fails because another writer put the same bytes in
// between is not taken as its own: it is ErrExists.
func TestS3RetriedCreateMeetsSameBytes(t *testing.T) {
	c, puts := lossy(t, "a.json", true)
	if _, err := c.Create("a.json", []byte("same")); !errors.Is(err, ErrExists) {
		t.Fatalf("create = %v; want ErrExists", err)
	}
	if puts.Load() < 2 {
		t.Fatalf("the PUT was sent %d times; want it sent again", puts.Load())
	}
}
