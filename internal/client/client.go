// Package client is the HTTP client for the VPS GB public API v1
// (https://www.vpsgb.co.uk/api/v1). Authentication is an app token sent as
// `Authorization: Bearer vgb_...`; the token is never put in a URL.
//
// Every response body is either {"data": ..., "meta": ...} or
// {"error": {"code", "message", "details", "request_id"}}. Errors come back as
// *APIError so callers can branch on Code rather than on message text.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultEndpoint is the public origin. Use the www host: the API is
// served only there.
const DefaultEndpoint = "https://www.vpsgb.co.uk/api/v1"

type Client struct {
	endpoint   string
	token      string
	userAgent  string
	http       *http.Client
	maxRetries int
	// sleep is replaced in tests so retry back-off does not slow the suite.
	sleep func(context.Context, time.Duration) error
}

type Option func(*Client)

func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }
func WithUserAgent(ua string) Option       { return func(c *Client) { c.userAgent = ua } }
func WithMaxRetries(n int) Option          { return func(c *Client) { c.maxRetries = n } }
func WithSleep(f func(context.Context, time.Duration) error) Option {
	return func(c *Client) { c.sleep = f }
}

func New(endpoint, token string, opts ...Option) *Client {
	c := &Client{
		endpoint:  strings.TrimRight(endpoint, "/"),
		token:     token,
		userAgent: "terraform-provider-vpsgb/dev",
		// 150 s: a paid create can take well over a minute. A shorter client
		// timeout would give up while the order is still being written.
		http:       &http.Client{Timeout: 150 * time.Second},
		maxRetries: 4,
		sleep:      sleepCtx,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// APIError is a non-2xx answer from the API.
type APIError struct {
	Status    int             `json:"-"`
	Code      string          `json:"code"`
	Message   string          `json:"message"`
	Details   json.RawMessage `json:"details"`
	RequestID string          `json:"request_id"`
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("VPS GB API %d %s: %s", e.Status, e.Code, e.Message)
	if e.RequestID != "" {
		msg += " (request " + e.RequestID + ")"
	}
	return msg
}

// IsNotFound reports whether err is a 404 from the API.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// HasCode reports whether err is an APIError with the given code.
func HasCode(err error, code string) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == code
}

// Reason is details.reason, or "".
func (e *APIError) Reason() string {
	var d struct {
		Reason string `json:"reason"`
	}
	if len(e.Details) == 0 || json.Unmarshal(e.Details, &d) != nil {
		return ""
	}
	return d.Reason
}

// FieldErrors decodes details.fields of a validation_failed error, if present.
func (e *APIError) FieldErrors() []FieldError {
	var d struct {
		Fields []FieldError `json:"fields"`
	}
	if len(e.Details) == 0 || json.Unmarshal(e.Details, &d) != nil {
		return nil
	}
	return d.Fields
}

// FieldError is one entry of details.fields on a 422 validation_failed. Pointer
// is a JSON Pointer into the request body ("/listeners/0/port").
type FieldError struct {
	Pointer string `json:"pointer"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Pagination is meta.pagination on list responses. Cursors are opaque: pass
// NextCursor back unchanged; nil means this was the last page. Total may be
// null when counting would mean a second full read of the backend.
type Pagination struct {
	NextCursor *string `json:"next_cursor"`
	Total      *int    `json:"total"`
}

type envelope struct {
	Data json.RawMessage `json:"data"`
	Meta *struct {
		Pagination *Pagination `json:"pagination"`
	} `json:"meta"`
	Error *APIError `json:"error"`
}

// Request describes one call. Path is relative to the endpoint ("/servers").
type Request struct {
	Method string
	Path   string
	Query  url.Values
	Body   any
	// IdempotencyKey is sent as the Idempotency-Key header. A POST/PUT/PATCH/
	// DELETE is only ever retried when it carries one: the API replays the stored
	// response for a repeated key, so a retry after a dropped connection cannot
	// create a second order.
	IdempotencyKey string
	// Idempotent marks a request that is safe to repeat by its nature -- an
	// authoritative PUT (firewall rules, tags) leaves the same result however
	// often it runs -- so it is retried like a GET without an Idempotency-Key.
	// (With a key, a retry after a 5xx would wait on the first attempt's
	// reservation instead of simply running again.)
	Idempotent bool
}

// NewIdempotencyKey returns a random key suitable for one logical operation.
// Callers that may retry an operation across Terraform runs should derive a
// stable key instead (see provider docs for paid creates).
func NewIdempotencyKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Do performs the request and decodes the "data" member into out (if non-nil).
// It returns the pagination meta when present.
func (c *Client) Do(ctx context.Context, r Request, out any) (*Pagination, error) {
	var bodyBytes []byte
	if r.Body != nil {
		b, err := json.Marshal(r.Body)
		if err != nil {
			return nil, fmt.Errorf("encoding request: %w", err)
		}
		bodyBytes = b
	}
	u := c.endpoint + r.Path
	if len(r.Query) > 0 {
		u += "?" + r.Query.Encode()
	}
	retryable := r.Method == http.MethodGet || r.Method == http.MethodHead || r.IdempotencyKey != "" || r.Idempotent

	var lastErr error
	for attempt := 0; ; attempt++ {
		pg, wait, err := c.once(ctx, r, u, bodyBytes, out)
		if err == nil {
			return pg, nil
		}
		lastErr = err
		if !retryable || attempt >= c.maxRetries || !shouldRetry(err) {
			return nil, lastErr
		}
		if wait <= 0 {
			wait = backoff(attempt)
		}
		if serr := c.sleep(ctx, wait); serr != nil {
			return nil, lastErr
		}
	}
}

func (c *Client) once(ctx context.Context, r Request, u string, body []byte, out any) (*Pagination, time.Duration, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, u, rd)
	if err != nil {
		return nil, 0, fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.IdempotencyKey != "" {
		req.Header.Set("Idempotency-Key", r.IdempotencyKey)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, &transportError{fmt.Errorf("calling %s %s: %w", r.Method, r.Path, err)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, 0, &transportError{fmt.Errorf("reading response: %w", err)}
	}
	wait := retryAfter(resp.Header.Get("Retry-After"))

	var env envelope
	jsonErr := json.Unmarshal(raw, &env)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if jsonErr == nil && env.Error != nil {
			env.Error.Status = resp.StatusCode
			return nil, wait, env.Error
		}
		return nil, wait, &APIError{Status: resp.StatusCode, Code: "http_" + strconv.Itoa(resp.StatusCode),
			Message: fmt.Sprintf("unexpected response: %.200s", raw)}
	}
	if resp.StatusCode == http.StatusNoContent || out == nil {
		return pageOf(env), 0, nil
	}
	if jsonErr != nil {
		return nil, 0, fmt.Errorf("decoding response from %s %s: %w", r.Method, r.Path, jsonErr)
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return nil, 0, fmt.Errorf("decoding data from %s %s: %w", r.Method, r.Path, err)
	}
	return pageOf(env), 0, nil
}

func pageOf(env envelope) *Pagination {
	if env.Meta != nil {
		return env.Meta.Pagination
	}
	return nil
}

type transportError struct{ err error }

func (t *transportError) Error() string { return t.err.Error() }
func (t *transportError) Unwrap() error { return t.err }

func shouldRetry(err error) bool {
	var te *transportError
	if errors.As(err, &te) {
		return true
	}
	var ae *APIError
	if errors.As(err, &ae) {
		if ae.Code == "request_in_progress" {
			return true // the first attempt with this key is still running
		}
		if ae.Code == "conflict" && ae.Reason() == "firewall_busy" {
			return true // another change to the same firewall holds its lock
		}
		switch ae.Status {
		case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout,
			520, 522, 524: // CDN: origin error, connection timed out, response timed out
			return true
		}
	}
	return false
}

func backoff(attempt int) time.Duration {
	d := time.Duration(math.Pow(2, float64(attempt))) * time.Second
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}

func retryAfter(h string) time.Duration {
	if h == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && n >= 0 {
		if n > 120 {
			n = 120
		}
		return time.Duration(n) * time.Second
	}
	return 0
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ListAll follows meta.pagination.next_cursor until exhausted, appending each
// page's items through add.
func ListAll[T any](ctx context.Context, c *Client, path string, q url.Values, add func([]T)) error {
	if q == nil {
		q = url.Values{}
	}
	q.Set("limit", "100")
	for {
		var items []T
		pg, err := c.Do(ctx, Request{Method: http.MethodGet, Path: path, Query: q}, &items)
		if err != nil {
			return err
		}
		add(items)
		if pg == nil || pg.NextCursor == nil || *pg.NextCursor == "" {
			return nil
		}
		q.Set("cursor", *pg.NextCursor)
	}
}
