// Package api is a small client for Anthropic's Messages API, written with
// the standard library only (no SDK) so it builds with Go 1.20 and stays
// light on old machines.
//
// Errors returned by the client can be turned into plain-English advice for
// the user with Explain. The API key is sent only in the x-api-key header; it
// never appears in errors, logs or String output.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Defaults used when the matching Client field is empty.
const (
	DefaultBaseURL = "https://api.anthropic.com"
	// APIVersion is the anthropic-version header value.
	APIVersion = "2023-06-01"
	// DefaultTimeout bounds a whole non-streamed request. Old laptops on
	// slow links need generous limits (big requests get more, see
	// uploadAllowance).
	DefaultTimeout = 5 * time.Minute
	// maxResponseBytes caps how much of a response body is read, so a
	// broken proxy can't make the client eat all memory.
	maxResponseBytes = 8 << 20
)

// Client talks to the Messages API. The zero value is not usable: set
// APIKey (New does this).
type Client struct {
	// APIKey is the user's Anthropic API key. Required.
	APIKey string
	// BaseURL defaults to DefaultBaseURL. Tests point it at a local server.
	BaseURL string
	// HTTPClient defaults to a client with DefaultTimeout.
	HTTPClient *http.Client
	// UserAgent is sent as the User-Agent header, e.g. "featherlight/v0.1.0".
	UserAgent string
	// StreamIdleTimeout ends a streamed reply that sends nothing for this
	// long. Defaults to DefaultStreamIdleTimeout.
	StreamIdleTimeout time.Duration
	// Retry says how often WithRetry sends a failed request again. The zero
	// value is the normal policy.
	Retry RetryPolicy
}

// New returns a client for the given API key with default settings.
func New(apiKey, userAgent string) *Client {
	return &Client{APIKey: apiKey, UserAgent: userAgent,
		HTTPClient: &http.Client{Timeout: DefaultTimeout, Transport: newTransport()}}
}

// String hides the key so a client printed with %v never leaks it.
func (c *Client) String() string {
	return fmt.Sprintf("api.Client{BaseURL: %q, APIKey: %s}", c.baseURL(), MaskKey(c.APIKey))
}

// GoString hides the key for %#v as well.
func (c *Client) GoString() string { return c.String() }

func (c *Client) baseURL() string {
	if c.BaseURL == "" {
		return DefaultBaseURL
	}
	return strings.TrimRight(c.BaseURL, "/")
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: DefaultTimeout}
}

// ErrNoAPIKey is returned when a request is made without an API key.
var ErrNoAPIKey = errors.New("no API key set")

// ValidationError means the request was rejected before it was sent.
type ValidationError struct{ Problem string }

func (e *ValidationError) Error() string { return "invalid request: " + e.Problem }

// Validate checks a request for mistakes the API would reject anyway, so the
// user gets a clear message without spending a round trip.
func (r *MessageRequest) Validate() error {
	switch {
	case strings.TrimSpace(r.Model) == "":
		return &ValidationError{"no model chosen"}
	case r.MaxTokens <= 0:
		return &ValidationError{"max tokens must be at least 1"}
	case len(r.Messages) == 0:
		return &ValidationError{"there are no messages to send"}
	case r.Messages[0].Role != RoleUser:
		return &ValidationError{"the first message must come from the user"}
	}
	for i, m := range r.Messages {
		if m.Role != RoleUser && m.Role != RoleAssistant {
			return &ValidationError{fmt.Sprintf("message %d has unknown role %q", i+1, m.Role)}
		}
		if len(m.Content) == 0 {
			return &ValidationError{fmt.Sprintf("message %d is empty", i+1)}
		}
	}
	return nil
}

// CreateMessage sends a request and waits for the complete reply.
func (c *Client) CreateMessage(ctx context.Context, req MessageRequest) (*MessageResponse, error) {
	req.Stream = false
	hc := *c.httpClient() // shallow copy so the caller's client is untouched
	if hc.Timeout > 0 {
		hc.Timeout += uploadAllowance(req)
	}
	resp, err := c.postWith(ctx, &hc, "/v1/messages", req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := readLimited(resp.Body)
	if err != nil {
		return nil, &NetworkError{Op: "reading the reply", Err: err}
	}
	var out MessageResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, &DecodeError{Err: err, Snippet: snippet(body)}
	}
	if out.Type != "" && out.Type != "message" {
		return nil, &DecodeError{Err: fmt.Errorf("unexpected reply type %q", out.Type), Snippet: snippet(body)}
	}
	out.RequestID = resp.Header.Get("request-id")
	return &out, nil
}

// postWith sends body as JSON to path using hc (streams use a client without
// a total timeout) and returns the response when its status is 2xx. Any
// other status is turned into an *APIError. The caller closes the returned
// body.
func (c *Client) postWith(ctx context.Context, hc *http.Client, path string, body MessageRequest) (*http.Response, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return nil, ErrNoAPIKey
	}
	if err := body.Validate(); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encoding request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+path, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}
	c.setHeaders(httpReq)
	if body.Stream {
		httpReq.Header.Set("accept", "text/event-stream")
	}

	resp, err := hc.Do(httpReq)
	if err != nil {
		return nil, &NetworkError{Op: "connecting to the API", Err: c.scrub(err)}
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		b, _ := readLimited(resp.Body)
		return nil, parseAPIError(resp, b)
	}
	return resp, nil
}

func (c *Client) setHeaders(r *http.Request) {
	r.Header.Set("x-api-key", c.APIKey)
	r.Header.Set("anthropic-version", APIVersion)
	r.Header.Set("content-type", "application/json")
	r.Header.Set("accept", "application/json")
	ua := c.UserAgent
	if ua == "" {
		ua = "featherlight"
	}
	r.Header.Set("user-agent", ua)
}

// scrub removes the API key from an error's text, in case a proxy or
// transport ever echoes a header back.
func (c *Client) scrub(err error) error {
	if err == nil || c.APIKey == "" || !strings.Contains(err.Error(), c.APIKey) {
		return err
	}
	return &scrubbedError{msg: strings.ReplaceAll(err.Error(), c.APIKey, MaskKey(c.APIKey)), err: err}
}

type scrubbedError struct {
	msg string
	err error
}

func (e *scrubbedError) Error() string { return e.msg }
func (e *scrubbedError) Unwrap() error { return e.err }

func readLimited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxResponseBytes+1))
	if err != nil {
		return b, err
	}
	if len(b) > maxResponseBytes {
		return b[:maxResponseBytes], fmt.Errorf("reply larger than %d MB", maxResponseBytes>>20)
	}
	return b, nil
}

// snippet returns the start of a body for error messages.
func snippet(b []byte) string {
	const n = 200
	s := strings.TrimSpace(string(b))
	if len(s) > n {
		s = s[:n] + "..."
	}
	return s
}

// MaskKey returns a form of an API key that is safe to show: the prefix and
// the last four characters, e.g. "sk-ant-...WXYZ". Short or empty keys are
// fully hidden.
func MaskKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return "(none)"
	}
	if len(key) < 16 {
		return "(hidden)"
	}
	prefix := ""
	if strings.HasPrefix(key, "sk-ant-") {
		prefix = "sk-ant-"
	}
	return prefix + "..." + key[len(key)-4:]
}
