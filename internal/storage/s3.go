package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsmiddleware "github.com/aws/aws-sdk-go-v2/aws/middleware"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

// S3 is the connector for a workspace in an S3-compatible bucket, such as
// Tigris. Create and replace are checked by the server: create sends
// If-None-Match: *, and replace sends If-Match and If-Unmodified-Since.
// Tigris ignores If-Unmodified-Since on DELETE, so delete compares the
// token with a HEAD first and then sends If-Match, which leaves a window of
// milliseconds, as on a local folder. Nothing is locked.
//
// The version token is the object's ETag and its Last-Modified time. The
// ETag of a single PUT is the MD5 of the content, so the time is what makes
// a rewrite of the same bytes a new version. A write reads its own
// Last-Modified with a HEAD, so the token it returns is the one a later Get
// returns. Last-Modified has a resolution of one second: an object deleted
// and created again with the same bytes within the same second keeps its old
// token (docs/ddd/decisions/ADR-002-s3-version-token.md).
type S3 struct {
	client      *s3.Client
	bucket      string
	prefix      string // "" or ending in "/"
	concurrency int
}

// S3Scheme starts a workspace that lives in a bucket: s3://<bucket>/<prefix>.
const S3Scheme = "s3://"

// S3Options are the connector's settings; the zero value of each field
// means its default.
type S3Options struct {
	Endpoint    string        // default: the SDK's, which reads AWS_ENDPOINT_URL_S3 and AWS_ENDPOINT_URL
	PathStyle   bool          // path-style addressing instead of virtual hosts
	Concurrency int           // parallel reads in GetMany; default 64
	Timeout     time.Duration // per request; default 10s
}

// S3OptionsFromEnv reads the KRAVIS_S3_* variables.
func S3OptionsFromEnv(getenv func(string) string) (S3Options, error) {
	o := S3Options{Endpoint: getenv("KRAVIS_S3_ENDPOINT")}
	var err error
	if v := getenv("KRAVIS_S3_PATH_STYLE"); v != "" {
		if o.PathStyle, err = strconv.ParseBool(v); err != nil {
			return o, fmt.Errorf("KRAVIS_S3_PATH_STYLE: %w", err)
		}
	}
	if v := getenv("KRAVIS_S3_CONCURRENCY"); v != "" {
		if o.Concurrency, err = strconv.Atoi(v); err != nil || o.Concurrency < 1 {
			return o, fmt.Errorf("KRAVIS_S3_CONCURRENCY: %q is not a positive number", v)
		}
	}
	if v := getenv("KRAVIS_S3_TIMEOUT"); v != "" {
		if o.Timeout, err = time.ParseDuration(v); err != nil || o.Timeout <= 0 {
			return o, fmt.Errorf("KRAVIS_S3_TIMEOUT: %q is not a positive duration, such as 10s", v)
		}
	}
	return o, nil
}

// ParseS3URL splits s3://<bucket>/<prefix>. ok is false for anything else.
func ParseS3URL(u string) (bucket, prefix string, ok bool) {
	rest, found := strings.CutPrefix(u, S3Scheme)
	if !found {
		return "", "", false
	}
	bucket, prefix, _ = strings.Cut(rest, "/")
	return bucket, strings.Trim(prefix, "/"), bucket != ""
}

// NewS3 returns the connector for the workspace at url, s3://<bucket>/<prefix>,
// with the credentials, region and endpoint of the AWS SDK's standard chain.
// The region defaults to auto, as Tigris expects.
func NewS3(url string, o S3Options) (*S3, error) {
	bucket, prefix, ok := ParseS3URL(url)
	if !ok {
		return nil, fmt.Errorf("%q is not a bucket URL: use s3://<bucket>/<prefix>: %w", url, ErrUnavailable)
	}
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	cfg, err := config.LoadDefaultConfig(context.Background(),
		config.WithHTTPClient(awshttp.NewBuildableClient().WithTimeout(o.Timeout)),
		config.WithRetryer(retryer),
		// Leave out the new default checksums, which not every S3-compatible
		// store accepts.
		config.WithRequestChecksumCalculation(aws.RequestChecksumCalculationWhenRequired),
		config.WithResponseChecksumValidation(aws.ResponseChecksumValidationWhenRequired),
	)
	if err != nil {
		return nil, fmt.Errorf("the S3 configuration: %w", errors.Join(ErrUnavailable, err))
	}
	if cfg.Region == "" {
		cfg.Region = "auto"
	}
	client := s3.NewFromConfig(cfg, func(so *s3.Options) {
		if o.Endpoint != "" {
			so.BaseEndpoint = aws.String(o.Endpoint)
		}
		so.UsePathStyle = o.PathStyle
	})
	return newS3(client, bucket, prefix, o.Concurrency), nil
}

func newS3(client *s3.Client, bucket, prefix string, concurrency int) *S3 {
	if prefix != "" {
		prefix += "/"
	}
	if concurrency < 1 {
		concurrency = 64
	}
	return &S3{client: client, bucket: bucket, prefix: prefix, concurrency: concurrency}
}

// retryer is the SDK's standard retryer, which retries 5xx and throttling,
// except that a failed condition (412) or a conflicting write (409) never
// retries: the Store rereads and reapplies instead.
func retryer() aws.Retryer {
	return retry.NewStandard(func(o *retry.StandardOptions) {
		o.Retryables = append([]retry.IsErrorRetryable{retry.IsErrorRetryableFunc(func(err error) aws.Ternary {
			if s := status(err); s == http.StatusConflict || s == http.StatusPreconditionFailed {
				return aws.FalseTernary
			}
			return aws.UnknownTernary
		})}, o.Retryables...)
	})
}

// status is the HTTP status of a failed request, 0 when there was no
// response.
func status(err error) int {
	var re *smithyhttp.ResponseError
	if errors.As(err, &re) {
		return re.HTTPStatusCode()
	}
	return 0
}

func (s *S3) key(p string) string { return s.prefix + p }

// s3Err maps a failed request to the connector's errors: 404 is
// ErrNotFound, and anything else is ErrUnavailable. Callers handle 409 and
// 412 before.
func s3Err(op, p string, err error) error {
	if status(err) == http.StatusNotFound {
		return fail(op, p, ErrNotFound)
	}
	return fail(op, p, unavailable(err))
}

// unavailable wraps a failed request in ErrUnavailable and ErrBucket, and
// in ErrDenied when the bucket refused the credentials.
func unavailable(err error) error {
	if s := status(err); s == http.StatusUnauthorized || s == http.StatusForbidden {
		return errors.Join(ErrUnavailable, ErrBucket, ErrDenied, err)
	}
	return errors.Join(ErrUnavailable, ErrBucket, err)
}

// The token is <etag>|<Last-Modified in Unix seconds>.
func makeToken(etag string, modified time.Time) Token {
	return Token(etag + "|" + strconv.FormatInt(modified.Unix(), 10))
}

func parseToken(t Token) (etag string, modified time.Time, ok bool) {
	etag, secs, ok := strings.Cut(string(t), "|")
	n, err := strconv.ParseInt(secs, 10, 64)
	if !ok || etag == "" || err != nil {
		return "", time.Time{}, false
	}
	return etag, time.Unix(n, 0).UTC(), true
}

// unmodifiedSince adds the If-Unmodified-Since header, which the SDK has no
// field for on PutObject and DeleteObject.
func unmodifiedSince(t time.Time) func(*s3.Options) {
	return s3.WithAPIOptions(smithyhttp.AddHeaderValue("If-Unmodified-Since", t.Format(http.TimeFormat)))
}

// countAttempts counts in n the times the SDK sends a request, retries
// included.
func countAttempts(n *int) func(*s3.Options) {
	return func(o *s3.Options) {
		o.APIOptions = append(o.APIOptions, func(st *middleware.Stack) error {
			return st.Finalize.Insert(middleware.FinalizeMiddlewareFunc("CountAttempts",
				func(ctx context.Context, in middleware.FinalizeInput, next middleware.FinalizeHandler) (middleware.FinalizeOutput, middleware.Metadata, error) {
					*n++
					return next.HandleFinalize(ctx, in)
				}), "Retry", middleware.After)
		})
	}
}

// writeMeta is the user metadata that names the call that wrote an object:
// a random nonce, the same in every attempt of one call.
const writeMeta = "kravis-write"

func newNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// own says whether a conditional PUT that failed its condition failed
// against itself: it was sent more than once, because a response was lost,
// and the object carries its nonce. Then the bucket applied an earlier
// attempt, and own returns the token of that write. Another writer's
// object, even with the same bytes, has another nonce or none.
func (s *S3) own(p, nonce string, sent int) (Token, bool) {
	if sent < 2 {
		return "", false
	}
	out, err := s.client.HeadObject(context.Background(), &s3.HeadObjectInput{Bucket: &s.bucket, Key: aws.String(s.key(p))})
	if err != nil || out.Metadata[writeMeta] != nonce {
		return "", false
	}
	return makeToken(aws.ToString(out.ETag), aws.ToTime(out.LastModified)), true
}

// Get implements Connector.
func (s *S3) Get(p string) ([]byte, Token, error) {
	if err := validPath("get", p); err != nil {
		return nil, "", err
	}
	out, err := s.client.GetObject(context.Background(), &s3.GetObjectInput{Bucket: &s.bucket, Key: aws.String(s.key(p))})
	if err != nil {
		return nil, "", s3Err("get", p, err)
	}
	defer func() { _ = out.Body.Close() }()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, "", fail("get", p, unavailable(err))
	}
	return data, makeToken(aws.ToString(out.ETag), aws.ToTime(out.LastModified)), nil
}

// Create implements Connector.
func (s *S3) Create(p string, data []byte) (Token, error) {
	if err := validPath("create", p); err != nil {
		return "", err
	}
	var sent int
	nonce := newNonce()
	out, err := s.client.PutObject(context.Background(), &s3.PutObjectInput{
		Bucket: &s.bucket, Key: aws.String(s.key(p)), Body: bytes.NewReader(data),
		IfNoneMatch: aws.String("*"), Metadata: map[string]string{writeMeta: nonce},
	}, countAttempts(&sent))
	if err != nil {
		if st := status(err); st == http.StatusPreconditionFailed || st == http.StatusConflict {
			if token, ok := s.own(p, nonce, sent); ok {
				return token, nil
			}
			return "", fail("create", p, ErrExists)
		}
		return "", s3Err("create", p, err)
	}
	return s.written(p, out), nil
}

// Replace implements Connector.
func (s *S3) Replace(p string, data []byte, token Token) (Token, error) {
	if err := validPath("replace", p); err != nil {
		return "", err
	}
	etag, modified, ok := parseToken(token)
	if !ok {
		return "", s.mismatch("replace", p)
	}
	var sent int
	nonce := newNonce()
	out, err := s.client.PutObject(context.Background(), &s3.PutObjectInput{
		Bucket: &s.bucket, Key: aws.String(s.key(p)), Body: bytes.NewReader(data),
		IfMatch: aws.String(etag), Metadata: map[string]string{writeMeta: nonce},
	}, unmodifiedSince(modified), countAttempts(&sent))
	if err != nil {
		if st := status(err); st == http.StatusPreconditionFailed || st == http.StatusConflict {
			if token, ok := s.own(p, nonce, sent); ok {
				return token, nil
			}
			return "", s.mismatch("replace", p)
		}
		return "", s3Err("replace", p, err)
	}
	return s.written(p, out), nil
}

// Delete implements Connector. Tigris checks If-Match on a DELETE but not
// If-Unmodified-Since, so a HEAD checks the token first, as the server
// would: the same ETag, and a Last-Modified no later than the token's time.
// The same bytes written again have the same ETag.
func (s *S3) Delete(p string, token Token) error {
	if err := validPath("delete", p); err != nil {
		return err
	}
	etag, modified, ok := parseToken(token)
	if !ok {
		return s.mismatch("delete", p)
	}
	head, err := s.client.HeadObject(context.Background(), &s3.HeadObjectInput{Bucket: &s.bucket, Key: aws.String(s.key(p))})
	if err != nil {
		return s3Err("delete", p, err)
	}
	// The test of If-Unmodified-Since: a token whose time is the PUT's
	// Date, later than its Last-Modified, still matches.
	if aws.ToString(head.ETag) != etag || aws.ToTime(head.LastModified).Truncate(time.Second).After(modified) {
		return fail("delete", p, ErrTokenMismatch)
	}
	_, err = s.client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
		Bucket: &s.bucket, Key: aws.String(s.key(p)), IfMatch: aws.String(etag),
	}, unmodifiedSince(modified))
	if err != nil {
		if st := status(err); st == http.StatusPreconditionFailed || st == http.StatusConflict {
			return s.mismatch("delete", p)
		}
		return s3Err("delete", p, err)
	}
	return nil
}

// mismatch is the error of a failed condition: ErrNotFound when the object
// is gone, as a server may answer 412 to If-Match on a missing object, and
// ErrTokenMismatch otherwise.
func (s *S3) mismatch(op, p string) error {
	_, err := s.client.HeadObject(context.Background(), &s3.HeadObjectInput{Bucket: &s.bucket, Key: aws.String(s.key(p))})
	if status(err) == http.StatusNotFound {
		return fail(op, p, ErrNotFound)
	}
	return fail(op, p, ErrTokenMismatch)
}

// written returns the token of the PUT that gave out. A PUT response has no
// Last-Modified, so a HEAD conditional on the PUT's ETag reads it. If that
// fails, the object changed since or the HEAD did, and the response's Date,
// which is no earlier than the write, stands in: it still makes a valid
// condition, though a later Get gives another token.
func (s *S3) written(p string, out *s3.PutObjectOutput) Token {
	etag := aws.ToString(out.ETag)
	head, err := s.client.HeadObject(context.Background(), &s3.HeadObjectInput{
		Bucket: &s.bucket, Key: aws.String(s.key(p)), IfMatch: aws.String(etag),
	})
	if err == nil && head.LastModified != nil {
		return makeToken(etag, *head.LastModified)
	}
	var date time.Time
	if raw, ok := awsmiddleware.GetRawResponse(out.ResultMetadata).(*smithyhttp.Response); ok {
		date, _ = http.ParseTime(raw.Header.Get("Date"))
	}
	return makeToken(etag, date)
}

// List implements Connector. It leaves out folder markers (keys that end
// in /, as tigrisfs creates) and the temporary files of Local.
func (s *S3) List(prefix string) ([]string, error) {
	if i := strings.LastIndex(prefix, "/"); i > 0 {
		if err := validPath("list", prefix[:i]); err != nil {
			return nil, err
		}
	}
	var paths []string
	pages := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{Bucket: &s.bucket, Prefix: aws.String(s.key(prefix))})
	for pages.HasMorePages() {
		page, err := pages.NextPage(context.Background())
		if err != nil {
			return nil, fail("list", prefix, unavailable(err))
		}
		for _, o := range page.Contents {
			p := strings.TrimPrefix(aws.ToString(o.Key), s.prefix)
			name := path.Base(p)
			if strings.HasSuffix(p, "/") || (strings.HasPrefix(name, ".") && strings.Contains(name, tempMark)) {
				continue
			}
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// Location returns the bucket's location constraint, as GetBucketLocation
// gives it: Tigris answers "global" for a Global bucket.
func (s *S3) Location() (string, error) {
	out, err := s.client.GetBucketLocation(context.Background(), &s3.GetBucketLocationInput{Bucket: &s.bucket})
	if err != nil {
		return "", fail("location", s.bucket, unavailable(err))
	}
	return string(out.LocationConstraint), nil
}

// GetMany implements BatchGetter, with up to the configured number of
// reads in flight.
func (s *S3) GetMany(paths []string) []Object {
	objs := make([]Object, len(paths))
	sem := make(chan struct{}, s.concurrency)
	var wg sync.WaitGroup
	for i, p := range paths {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			objs[i].Path = p
			objs[i].Data, objs[i].Token, objs[i].Err = s.Get(p)
		}()
	}
	wg.Wait()
	return objs
}

// S3FromEnv opens the connector for url with the options of the environment.
func S3FromEnv(url string) (*S3, error) {
	o, err := S3OptionsFromEnv(os.Getenv)
	if err != nil {
		return nil, errors.Join(ErrUnavailable, err)
	}
	return NewS3(url, o)
}
