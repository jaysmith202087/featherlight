package api

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// testKey looks like a real key so leak checks are meaningful. It is not one.
const testKey = "sk-ant-api03-TESTONLY-not-a-real-key-0000000000000000-ABCD"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func validRequest() MessageRequest {
	return MessageRequest{
		Model:     "claude-haiku-4-5",
		MaxTokens: 256,
		Messages:  []Message{UserText("Hello")},
	}
}

// serve returns a client pointed at a test server that runs h.
func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{APIKey: testKey, BaseURL: srv.URL, UserAgent: "featherlight/test", Retry: RetryPolicy{Attempts: 1}}
}

// replyWith serves a fixture with the given status.
func replyWith(t *testing.T, status int, name string, headers map[string]string) http.HandlerFunc {
	body := fixture(t, name)
	return func(w http.ResponseWriter, r *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		if strings.HasSuffix(name, ".html") {
			w.Header().Set("Content-Type", "text/html")
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		w.Write(body)
	}
}

func TestCreateMessageSendsCorrectRequest(t *testing.T) {
	ok := fixture(t, "message_ok.json")
	temp := 0.5
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
			t.Errorf("got %s %s, want POST /v1/messages", r.Method, r.URL.Path)
		}
		want := map[string]string{
			"x-api-key":         testKey,
			"anthropic-version": "2023-06-01",
			"content-type":      "application/json",
			"user-agent":        "featherlight/test",
		}
		for k, v := range want {
			if got := r.Header.Get(k); got != v {
				t.Errorf("header %s = %q, want %q", k, got, v)
			}
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("Authorization header must not be sent")
		}
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "claude-haiku-4-5" || body["max_tokens"] != float64(256) {
			t.Errorf("model/max_tokens wrong: %v", body)
		}
		if body["system"] != "Be brief." || body["temperature"] != 0.5 {
			t.Errorf("system/temperature wrong: %v", body)
		}
		if _, has := body["stream"]; has {
			t.Error("stream must be omitted for CreateMessage")
		}
		msgs := body["messages"].([]interface{})
		first := msgs[0].(map[string]interface{})
		content := first["content"].([]interface{})[0].(map[string]interface{})
		if first["role"] != "user" || content["type"] != "text" || content["text"] != "Hello" {
			t.Errorf("message wrong: %v", first)
		}
		w.Header().Set("request-id", "req_fixtureok")
		w.Write(ok)
	})
	req := validRequest()
	req.System = "Be brief."
	req.Temperature = &temp
	req.Stream = true // must be forced off
	resp, err := c.CreateMessage(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := resp.Text(), "Hello! Old laptops still have plenty of life in them."; got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
	if resp.StopReason != StopEndTurn || resp.StopNote() != "" {
		t.Errorf("stop = %q note %q", resp.StopReason, resp.StopNote())
	}
	if resp.Usage.InputTokens != 14 || resp.Usage.OutputTokens != 15 {
		t.Errorf("usage = %+v", resp.Usage)
	}
	if resp.RequestID != "req_fixtureok" || resp.ID == "" || resp.Model == "" {
		t.Errorf("ids: %+v", resp)
	}
}

func TestCreateMessageJoinsTextAndKeepsOtherBlocks(t *testing.T) {
	c := serve(t, replyWith(t, 200, "message_max_tokens.json", nil))
	resp, err := c.CreateMessage(context.Background(), validRequest())
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Text(); got != "Here is the first part of a long answer" {
		t.Errorf("Text() = %q", got)
	}
	if len(resp.Content) != 3 || resp.Content[0].Type != "thinking" {
		t.Errorf("content = %+v", resp.Content)
	}
	if !strings.Contains(resp.StopNote(), "length limit") {
		t.Errorf("StopNote() = %q", resp.StopNote())
	}
}

func TestErrorFixtures(t *testing.T) {
	cases := []struct {
		fixture   string
		status    int
		headers   map[string]string
		errType   string
		retryable bool
		explain   string // must appear in Explain
	}{
		{"error_401.json", 401, nil, "authentication_error", false, "API key was not accepted"},
		{"error_400_credit.json", 400, nil, "invalid_request_error", false, "out of credit"},
		{"error_400_invalid.json", 400, nil, "invalid_request_error", false, "roles must alternate"},
		{"error_403.json", 403, nil, "permission_error", false, "isn't allowed"},
		{"error_404_model.json", 404, nil, "not_found_error", false, "model name is wrong"},
		{"error_413.json", 413, nil, "request_too_large", false, "too large"},
		{"error_429.json", 429, map[string]string{"retry-after": "20"}, "rate_limit_error", true, "Wait 20 seconds"},
		{"error_429.json", 429, nil, "rate_limit_error", true, "Wait a minute"},
		{"error_500.json", 500, nil, "api_error", true, "internal problem"},
		{"error_529.json", 529, nil, "overloaded_error", true, "very busy"},
		{"proxy_502.html", 502, nil, "", true, "internal problem"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(fmt.Sprintf("%s_%d", tc.fixture, tc.status), func(t *testing.T) {
			h := map[string]string{"request-id": "req_fixture"}
			for k, v := range tc.headers {
				h[k] = v
			}
			c := serve(t, replyWith(t, tc.status, tc.fixture, h))
			_, err := c.CreateMessage(context.Background(), validRequest())
			var ae *APIError
			if !errors.As(err, &ae) {
				t.Fatalf("err = %T %v, want *APIError", err, err)
			}
			if ae.StatusCode != tc.status || ae.Type != tc.errType || ae.RequestID != "req_fixture" {
				t.Errorf("got %+v", ae)
			}
			if strings.HasSuffix(tc.fixture, ".html") && ae.Message != "" {
				t.Errorf("HTML body should not become the message: %q", ae.Message)
			}
			if got := IsRetryable(err); got != tc.retryable {
				t.Errorf("IsRetryable = %v, want %v", got, tc.retryable)
			}
			msg := Explain(err)
			if !strings.Contains(msg, tc.explain) {
				t.Errorf("Explain = %q, want it to contain %q", msg, tc.explain)
			}
			if !strings.Contains(msg, "req_fixture") {
				t.Errorf("Explain should include the request ID: %q", msg)
			}
			assertNoKey(t, err.Error(), msg)
		})
	}
}

func TestValidationNeverCallsAPI(t *testing.T) {
	var calls int32
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&calls, 1) })
	bad := []func(*MessageRequest){
		func(r *MessageRequest) { r.Model = " " },
		func(r *MessageRequest) { r.MaxTokens = 0 },
		func(r *MessageRequest) { r.Messages = nil },
		func(r *MessageRequest) { r.Messages = []Message{AssistantText("hi")} },
		func(r *MessageRequest) {
			r.Messages = append(r.Messages, Message{Role: "system", Content: []ContentBlock{TextBlock("x")}})
		},
		func(r *MessageRequest) { r.Messages = append(r.Messages, Message{Role: RoleAssistant}) },
	}
	for i, mutate := range bad {
		req := validRequest()
		mutate(&req)
		_, err := c.CreateMessage(context.Background(), req)
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("case %d: err = %v, want ValidationError", i, err)
			continue
		}
		if !strings.HasPrefix(Explain(err), "Featherlight didn't send this request") {
			t.Errorf("case %d: Explain = %q", i, Explain(err))
		}
	}
	if calls != 0 {
		t.Errorf("API was called %d times for invalid requests", calls)
	}
}

func TestNoAPIKey(t *testing.T) {
	c := &Client{APIKey: "  ", BaseURL: "http://127.0.0.1:1"}
	_, err := c.CreateMessage(context.Background(), validRequest())
	if !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(Explain(err), "featherlight setup") {
		t.Errorf("Explain = %q", Explain(err))
	}
}

func TestBadJSONReply(t *testing.T) {
	c := serve(t, replyWith(t, 200, "proxy_502.html", nil))
	_, err := c.CreateMessage(context.Background(), validRequest())
	var de *DecodeError
	if !errors.As(err, &de) {
		t.Fatalf("err = %v, want DecodeError", err)
	}
	if !strings.Contains(Explain(err), "couldn't be read") || IsRetryable(err) {
		t.Errorf("Explain = %q retryable=%v", Explain(err), IsRetryable(err))
	}
}

func TestUnexpectedReplyType(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"type":"error","error":{"type":"api_error","message":"x"}}`)
	})
	_, err := c.CreateMessage(context.Background(), validRequest())
	var de *DecodeError
	if !errors.As(err, &de) {
		t.Fatalf("err = %v, want DecodeError", err)
	}
}

func TestOversizedReplyIsRejected(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("x", 1<<20)
		io.WriteString(w, `{"type":"message","content":[{"type":"text","text":"`)
		for i := 0; i < 9; i++ {
			io.WriteString(w, chunk)
		}
		io.WriteString(w, `"}]}`)
	})
	_, err := c.CreateMessage(context.Background(), validRequest())
	var ne *NetworkError
	if !errors.As(err, &ne) || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("err = %v", err)
	}
}

func TestConnectionRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	c := &Client{APIKey: testKey, BaseURL: "http://" + addr}
	_, err = c.CreateMessage(context.Background(), validRequest())
	var ne *NetworkError
	if !errors.As(err, &ne) {
		t.Fatalf("err = %v", err)
	}
	msg := Explain(err)
	if !strings.Contains(msg, "refused") {
		t.Errorf("Explain = %q", msg)
	}
	if !IsRetryable(err) {
		t.Error("connection refused should be retryable")
	}
	assertNoKey(t, err.Error(), msg)
}

func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c := &Client{APIKey: testKey, BaseURL: srv.URL, HTTPClient: &http.Client{Timeout: 50 * time.Millisecond}}
	_, err := c.CreateMessage(context.Background(), validRequest())
	if err == nil {
		t.Fatal("expected a timeout")
	}
	if msg := Explain(err); !strings.Contains(msg, "timed out") {
		t.Errorf("Explain = %q", msg)
	}
	if !IsRetryable(err) {
		t.Error("timeout should be retryable")
	}
}

func TestCancel(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c := &Client{APIKey: testKey, BaseURL: srv.URL}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	_, err := c.CreateMessage(ctx, validRequest())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if Explain(err) != "Stopped." || IsRetryable(err) {
		t.Errorf("Explain = %q retryable=%v", Explain(err), IsRetryable(err))
	}
}

func TestUntrustedCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("request should not reach the server")
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	defer srv.Close()
	// A plain client doesn't trust the test server's self-signed certificate,
	// just as Windows 7 with stale roots won't trust the real one.
	c := &Client{APIKey: testKey, BaseURL: srv.URL, HTTPClient: &http.Client{Timeout: 5 * time.Second}}
	_, err := c.CreateMessage(context.Background(), validRequest())
	if err == nil {
		t.Fatal("expected a certificate error")
	}
	msg := Explain(err)
	if !strings.Contains(msg, "doesn't trust") {
		t.Errorf("Explain = %q", msg)
	}
	if IsRetryable(err) {
		t.Error("certificate errors are not retryable")
	}
	assertNoKey(t, err.Error(), msg)
}

func TestExplainNetworkCases(t *testing.T) {
	wrap := func(e error) error { return &NetworkError{Op: "connecting to the API", Err: e} }
	cases := []struct {
		err  error
		want string
	}{
		{wrap(x509.CertificateInvalidError{Reason: x509.Expired}), "date and time are wrong"},
		{wrap(x509.HostnameError{Host: "api.anthropic.com"}), "didn't match"},
		{wrap(x509.SystemRootsError{}), "doesn't trust"},
		{wrap(&net.DNSError{Name: "api.anthropic.com", Err: "no such host"}), "Couldn't find the API server (api.anthropic.com)"},
		{wrap(context.DeadlineExceeded), "timed out"},
		{wrap(io.ErrUnexpectedEOF), "connection dropped"},
		{wrap(errors.New("connectex: No connection could be made because the target machine actively refused it.")), "refused"},
		{wrap(errors.New("wsarecv: An existing connection was forcibly closed by the remote host.")), "connection dropped"},
		{wrap(errors.New("proxyconnect tcp: something odd")), "Couldn't reach the API"},
		{errors.New("plain"), "Something went wrong: plain"},
		{nil, ""},
	}
	for _, tc := range cases {
		got := Explain(tc.err)
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("Explain(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
	if IsRetryable(wrap(&net.DNSError{Name: "x", Err: "no such host"})) {
		t.Error("permanent DNS failure should not be retryable")
	}
	if !IsRetryable(wrap(&net.DNSError{Name: "x", Err: "timeout", IsTimeout: true})) {
		t.Error("DNS timeout should be retryable")
	}
	if IsRetryable(errors.New("plain")) || IsRetryable(nil) {
		t.Error("unknown errors should not be retryable")
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	cases := map[string]time.Duration{
		"":                              0,
		"7":                             7 * time.Second,
		"1.5":                           1500 * time.Millisecond,
		"-3":                            0,
		"soon":                          0,
		"Sun, 13 Dec 2026 12:02:00 GMT": 2 * time.Minute,
		"Sun, 13 Dec 2026 11:00:00 GMT": 0,
	}
	for in, want := range cases {
		if got := parseRetryAfter(in, now); got != want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestHumanDuration(t *testing.T) {
	cases := map[time.Duration]string{
		0:                       "1 second",
		1500 * time.Millisecond: "2 seconds",
		30 * time.Second:        "30 seconds",
		2 * time.Minute:         "2 minutes",
		150 * time.Second:       "3 minutes",
	}
	for in, want := range cases {
		if got := humanDuration(in); got != want {
			t.Errorf("humanDuration(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestMaskKeyAndClientString(t *testing.T) {
	if got := MaskKey(testKey); got != "sk-ant-...ABCD" {
		t.Errorf("MaskKey = %q", got)
	}
	if MaskKey("") != "(none)" || MaskKey("short") != "(hidden)" {
		t.Error("short/empty keys must be fully hidden")
	}
	if got := MaskKey("xxxxxxxxxxxxxxxxWXYZ"); got != "...WXYZ" {
		t.Errorf("MaskKey = %q", got)
	}
	c := New(testKey, "ua")
	for _, s := range []string{c.String(), fmt.Sprintf("%v", c), fmt.Sprintf("%#v", c), fmt.Sprintf("%+v", c)} {
		assertNoKey(t, s)
	}
}

func TestScrubRemovesKeyFromErrors(t *testing.T) {
	c := New(testKey, "")
	inner := errors.New("proxy said: bad header x-api-key: " + testKey)
	err := c.scrub(inner)
	assertNoKey(t, err.Error())
	if !errors.Is(err, inner) {
		t.Error("scrubbed error should still unwrap to the original")
	}
	if c.scrub(io.EOF) != io.EOF {
		t.Error("errors without the key should pass through unchanged")
	}
}

func TestStopNotes(t *testing.T) {
	for _, reason := range []string{StopMaxTokens, StopContextLimit, StopRefusal, StopPauseTurn} {
		if (&MessageResponse{StopReason: reason}).StopNote() == "" {
			t.Errorf("no note for %q", reason)
		}
	}
	for _, reason := range []string{StopEndTurn, StopSequence, ""} {
		if n := (&MessageResponse{StopReason: reason}).StopNote(); n != "" {
			t.Errorf("unexpected note for %q: %q", reason, n)
		}
	}
}

func assertNoKey(t *testing.T, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if strings.Contains(s, testKey) || strings.Contains(s, "TESTONLY") {
			t.Errorf("API key leaked in: %q", s)
		}
	}
}

func TestWithCacheBreakpoint(t *testing.T) {
	msgs := []Message{UserText("one"), AssistantText("two"), {Role: RoleUser, Content: []ContentBlock{TextBlock("a"), TextBlock("b")}}}
	out := WithCacheBreakpoint(msgs)
	for i, m := range msgs {
		for j, c := range m.Content {
			if c.CacheControl != nil {
				t.Fatalf("input message %d block %d was changed", i, j)
			}
		}
	}
	if len(out) != 3 || out[2].Content[1].CacheControl == nil || out[2].Content[0].CacheControl != nil || out[0].Content[0].CacheControl != nil {
		t.Fatalf("breakpoint in the wrong place: %+v", out)
	}
	b, err := json.Marshal(out[2])
	if err != nil {
		t.Fatal(err)
	}
	want := `{"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":"b","cache_control":{"type":"ephemeral"}}]}`
	if string(b) != want {
		t.Errorf("JSON = %s\nwant   %s", b, want)
	}
	if got := WithCacheBreakpoint(nil); len(got) != 0 {
		t.Errorf("nil input gave %v", got)
	}
	empty := WithCacheBreakpoint([]Message{{Role: RoleUser}})
	if len(empty) != 1 || len(empty[0].Content) != 0 {
		t.Errorf("message without blocks: %+v", empty)
	}
}
