package directory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bjarneo/cliamp/internal/appmeta"
)

// ExportURL is the Radio Browser backup's stable name for its latest daily
// station export: the only URL a Fetcher requests.
const ExportURL = "https://backups.radio-browser.info/radiobrowser_stations_latest.json.gz"

// Fetch bounds. The measured export was 6.18 MiB; the verification used a
// 16 MiB transfer cap and a 90-second limit.
const (
	DefaultMaxDownload  = 16 << 20
	DefaultFetchTimeout = 90 * time.Second
	// MaxRetryAfter caps how far ahead a Retry-After can defer the next
	// request, so a malformed or hostile value cannot disable refreshing.
	MaxRetryAfter = 7 * 24 * time.Hour
)

// ErrTooLarge means the download exceeded the Fetcher's bound.
var ErrTooLarge = errors.New("radio directory download too large")

// HTTPError is a response other than 200 or 304, including any redirect,
// which a Fetcher never follows. RetryAt is the time the server's
// Retry-After asked for, capped at MaxRetryAfter, or zero.
type HTTPError struct {
	Status  int
	RetryAt time.Time
}

func (e *HTTPError) Error() string {
	msg := fmt.Sprintf("radio directory download: HTTP %d %s", e.Status, http.StatusText(e.Status))
	if !e.RetryAt.IsZero() {
		msg += ", retry after " + e.RetryAt.UTC().Format(time.RFC3339)
	}
	return msg
}

// Fetcher makes conditional requests for the export. It performs one
// request per Fetch and no retries; scheduling and backoff are the
// caller's.
type Fetcher struct {
	// Client sends the request; a client with DefaultFetchTimeout when nil.
	// Its redirect policy is replaced: redirects are never followed.
	Client *http.Client
	// MaxBytes bounds the compressed download; DefaultMaxDownload when 0.
	MaxBytes int64
	// UserAgent identifies the client; appmeta.UserAgent() when empty.
	UserAgent string
	// Now is the clock for Retry-After; time.Now when nil.
	Now func() time.Time
}

// Download is the outcome of a successful Fetch. When NotModified, the
// export is unchanged and Body is nil. Otherwise Body is the downloaded
// export in a private temporary file, positioned at its start, and Source
// carries its validators. Close removes the file.
type Download struct {
	NotModified bool
	Body        *os.File
	Source      Source
}

// Close closes and removes the downloaded file, if any.
func (d Download) Close() error {
	if d.Body == nil {
		return nil
	}
	return errors.Join(d.Body.Close(), ignoreNotExist(os.Remove(d.Body.Name())))
}

func ignoreNotExist(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Fetch requests the export, conditionally on v when it carries
// validators, and saves a changed export to a temporary file in dir.
func (f *Fetcher) Fetch(ctx context.Context, v Validators, dir string) (Download, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ExportURL, nil)
	if err != nil {
		return Download{}, err
	}
	ua := f.UserAgent
	if ua == "" {
		ua = appmeta.UserAgent()
	}
	req.Header.Set("User-Agent", ua)
	// The export is itself gzip. Asking for identity keeps the transport
	// from decoding a compressed transfer behind the download bound.
	req.Header.Set("Accept-Encoding", "identity")
	if v.ETag != "" {
		req.Header.Set("If-None-Match", v.ETag)
	}
	if v.LastModified != "" {
		req.Header.Set("If-Modified-Since", v.LastModified)
	}

	resp, err := f.client().Do(req)
	if err != nil {
		return Download{}, fmt.Errorf("radio directory download: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return Download{NotModified: true, Source: sourceOf(resp)}, nil
	case http.StatusOK:
	default:
		return Download{}, &HTTPError{Status: resp.StatusCode, RetryAt: f.retryAt(resp.Header.Get("Retry-After"))}
	}

	limit := f.MaxBytes
	if limit <= 0 {
		limit = DefaultMaxDownload
	}
	if resp.ContentLength > limit {
		return Download{}, fmt.Errorf("%w: %d bytes declared, limit %d", ErrTooLarge, resp.ContentLength, limit)
	}
	file, err := os.CreateTemp(dir, "radio-directory-*.json.gz") // mode 0600
	if err != nil {
		return Download{}, fmt.Errorf("radio directory download: %w", err)
	}
	d := Download{Body: file, Source: sourceOf(resp)}
	n, err := io.Copy(file, io.LimitReader(resp.Body, limit+1))
	switch {
	case err != nil:
		err = fmt.Errorf("radio directory download: %w", err)
	case n > limit:
		err = fmt.Errorf("%w: more than %d bytes", ErrTooLarge, limit)
	default:
		_, err = file.Seek(0, io.SeekStart)
	}
	if err != nil {
		return Download{}, errors.Join(err, d.Close())
	}
	return d, nil
}

func (f *Fetcher) client() *http.Client {
	c := http.Client{Timeout: DefaultFetchTimeout}
	if f.Client != nil {
		c = *f.Client
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

func sourceOf(resp *http.Response) Source {
	return Source{URL: ExportURL, ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified")}
}

// retryAt interprets a Retry-After value, delay-seconds or an HTTP date,
// as a time no further than MaxRetryAfter ahead. A missing, malformed or
// past value is zero.
func (f *Fetcher) retryAt(value string) time.Time {
	now := time.Now
	if f.Now != nil {
		now = f.Now
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	var at time.Time
	if secs, err := strconv.ParseInt(value, 10, 64); err == nil {
		if secs <= 0 {
			return time.Time{}
		}
		at = now().Add(time.Duration(min(secs, int64(MaxRetryAfter/time.Second))) * time.Second)
	} else if t, err := http.ParseTime(value); err == nil {
		at = t
	} else {
		return time.Time{}
	}
	if !at.After(now()) {
		return time.Time{}
	}
	return minTime(at, now().Add(MaxRetryAfter))
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// Outcome is what one Refresh did.
type Outcome struct {
	NotModified bool
	Result      Result // the committed replacement, when the export changed
}

// Refresh makes one conditional request for the export with the committed
// generation's validators and applies the answer to s: an unchanged export
// only records the check, a changed one is downloaded to dir and replaces
// the directory, and any failure is recorded in Status (with the server's
// Retry-After, if any) while the committed generation stays as it was.
// It runs once, in the caller's goroutine; scheduling, jitter, backoff and
// honoring Status.RetryAt are the caller's.
//
// scheduled says the caller's schedule made this check, not a request. A
// scheduled check that is not retrying a failure (Status.Failures is 0)
// marks its export Source.Scheduled, so it can corroborate a contraction.
func Refresh(ctx context.Context, s *Store, f *Fetcher, dir string, scheduled bool) (Outcome, error) {
	st, err := s.Status(ctx)
	if err != nil {
		return Outcome{}, err
	}
	var v Validators
	if st.Generation > 0 {
		v = st.Validators
	}
	d, err := f.Fetch(ctx, v, dir)
	if err != nil {
		if ctx.Err() == nil {
			var retryAt time.Time
			if he := (*HTTPError)(nil); errors.As(err, &he) {
				retryAt = he.RetryAt
			}
			if ferr := s.RecordFailure(ctx, err.Error(), retryAt); ferr != nil {
				err = errors.Join(err, ferr)
			}
		}
		return Outcome{}, err
	}
	defer d.Close()
	if d.NotModified {
		return Outcome{NotModified: true}, s.MarkNotModified(ctx)
	}
	src := d.Source
	src.Scheduled = scheduled && st.Failures == 0
	res, err := s.Replace(ctx, d.Body, src)
	return Outcome{Result: res}, err
}
