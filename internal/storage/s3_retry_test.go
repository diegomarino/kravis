package storage

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Throttling is retried after a wait: 429, and 503 SlowDown.
func TestS3RetriesThrottling(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{{429, "TooManyRequests"}, {503, "SlowDown"}, {503, "ServiceUnavailable"}} {
		t.Run(fmt.Sprint(tc.status, tc.code), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					w.Header().Set("Content-Type", "application/xml")
					w.WriteHeader(tc.status)
					_, _ = fmt.Fprintf(w, "<Error><Code>%s</Code><Message>slow down</Message></Error>", tc.code)
					return
				}
				w.Header().Set("ETag", `"e"`)
				w.Header().Set("Last-Modified", time.Unix(1, 0).UTC().Format(http.TimeFormat))
				_, _ = w.Write([]byte("x"))
			}))
			defer srv.Close()
			c := newS3(s3.New(s3.Options{
				BaseEndpoint: aws.String(srv.URL), Region: "auto", UsePathStyle: true,
				Credentials: credentials.NewStaticCredentialsProvider("AKIAFAKEKEY", "fake-secret", ""),
				Retryer:     retryer(),
			}), "bucket", "ws", 0)
			data, _, err := c.Get("a.json")
			if err != nil || string(data) != "x" || calls.Load() != 2 {
				t.Fatalf("get = %q, %v after %d requests; want x after 2", data, err, calls.Load())
			}
		})
	}
}
