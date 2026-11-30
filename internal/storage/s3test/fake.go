// Package s3test is an in-memory S3 server for tests. It keeps the
// conditions as Tigris does: If-None-Match: * on PUT, If-Match on PUT, HEAD
// and DELETE, If-Unmodified-Since on PUT and HEAD but not on DELETE, and
// Last-Modified with a resolution of one second. It is not a model of Tigris: a test against the
// real bucket is the proof.
package s3test

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Server is the fake bucket server, path-style: /<bucket>/<key>.
type Server struct {
	*httptest.Server
	mu     sync.Mutex
	objs   map[string]object // by bucket/key
	offset time.Duration
	// PageSize is how many keys a list returns per page; default 1000.
	PageSize int
	// Location is what GetBucketLocation returns, such as "global".
	Location string
	// FailHeadIfMatch answers 412 to every HEAD with If-Match, as when
	// another write lands between a PUT and the HEAD that follows it.
	FailHeadIfMatch bool
}

type object struct {
	data []byte
	etag string
	mod  time.Time
	meta http.Header // the x-amz-meta- headers of the PUT
}

// New starts a server that stops with the test.
func New(t testing.TB) *Server {
	s := &Server{objs: map[string]object{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Advance moves the server's clock forward, as time passing would.
func (s *Server) Advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.offset += d
}

// Put stores an object directly, as an upload by another tool would.
func (s *Server) Put(bucket, key string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objs[bucket+"/"+key] = object{data, etagOf(data), s.now(), nil}
}

// Prefix is a fresh prefix for one test run in a real bucket:
// kravis-test/<random>.
func Prefix() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "kravis-test/" + hex.EncodeToString(b)
}

// Credentials sets fake credentials in the environment for the test, so it
// cannot be parallel.
func Credentials(t testing.TB) {
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIAFAKEKEY")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "fake-secret")
	t.Setenv("AWS_REGION", "auto")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_CONFIG_FILE", "/nonexistent")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/nonexistent")
}

func (s *Server) now() time.Time { return time.Now().Add(s.offset).UTC() }

func etagOf(data []byte) string {
	sum := md5.Sum(data)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

func fail(w http.ResponseWriter, code int, s3code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(code)
	_, _ = fmt.Fprintf(w, "<Error><Code>%s</Code><Message>%s</Message></Error>", s3code, s3code)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	w.Header().Set("Date", s.now().Format(http.TimeFormat))
	if r.Method == http.MethodGet && r.URL.Query().Has("location") {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = fmt.Fprintf(w, `<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/">%s</LocationConstraint>`, s.Location)
		return
	}
	if r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" {
		s.list(w, r, bucket)
		return
	}
	id := bucket + "/" + key
	o, exists := s.objs[id]
	// The conditions, in the order of RFC 9110.
	if r.Method == http.MethodHead && r.Header.Get("If-Match") != "" && s.FailHeadIfMatch {
		fail(w, http.StatusPreconditionFailed, "PreconditionFailed")
		return
	}
	if m := r.Header.Get("If-Match"); m != "" {
		if !exists {
			fail(w, http.StatusNotFound, "NoSuchKey")
			return
		}
		if m != o.etag {
			fail(w, http.StatusPreconditionFailed, "PreconditionFailed")
			return
		}
	}
	if v := r.Header.Get("If-Unmodified-Since"); v != "" && exists && r.Method != http.MethodDelete {
		t, err := http.ParseTime(v)
		if err != nil || o.mod.Truncate(time.Second).After(t) {
			fail(w, http.StatusPreconditionFailed, "PreconditionFailed")
			return
		}
	}
	if r.Header.Get("If-None-Match") == "*" && exists {
		fail(w, http.StatusPreconditionFailed, "PreconditionFailed")
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		if !exists {
			fail(w, http.StatusNotFound, "NoSuchKey")
			return
		}
		w.Header().Set("ETag", o.etag)
		w.Header().Set("Last-Modified", o.mod.Format(http.TimeFormat))
		w.Header().Set("Content-Length", strconv.Itoa(len(o.data)))
		for k, v := range o.meta {
			w.Header()[k] = v
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write(o.data)
		}
	case http.MethodPut:
		data, err := io.ReadAll(r.Body)
		if err != nil {
			fail(w, http.StatusBadRequest, "IncompleteBody")
			return
		}
		o = object{data, etagOf(data), s.now(), http.Header{}}
		for k, v := range r.Header {
			if strings.HasPrefix(strings.ToLower(k), "x-amz-meta-") {
				o.meta[k] = v
			}
		}
		s.objs[id] = o
		w.Header().Set("ETag", o.etag)
		// The response leaves in the next second, as a slow one may: its
		// Date is later than the object's Last-Modified.
		w.Header().Set("Date", o.mod.Add(time.Second).Format(http.TimeFormat))
	case http.MethodDelete:
		if !exists && r.Header.Get("If-Match") == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		delete(s.objs, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed")
	}
}

type listResult struct {
	XMLName               xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListBucketResult"`
	Name                  string
	Prefix                string
	KeyCount              int
	MaxKeys               int
	IsTruncated           bool
	NextContinuationToken string `xml:",omitempty"`
	Contents              []listEntry
}

type listEntry struct {
	Key          string
	ETag         string
	Size         int
	LastModified string
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, bucket string) {
	q := r.URL.Query()
	prefix, after := q.Get("prefix"), q.Get("continuation-token")
	size := s.PageSize
	if size == 0 {
		size = 1000
	}
	var keys []string
	for id := range s.objs {
		if k, ok := strings.CutPrefix(id, bucket+"/"); ok && strings.HasPrefix(k, prefix) && k > after {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	res := listResult{Name: bucket, Prefix: prefix, MaxKeys: size}
	if len(keys) > size {
		keys, res.IsTruncated, res.NextContinuationToken = keys[:size], true, keys[size-1]
	}
	res.KeyCount = len(keys)
	for _, k := range keys {
		o := s.objs[bucket+"/"+k]
		res.Contents = append(res.Contents, listEntry{k, o.etag, len(o.data), o.mod.Format("2006-01-02T15:04:05.000Z")})
	}
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(res)
}
