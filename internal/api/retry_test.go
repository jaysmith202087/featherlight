package api

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// fakeTime is a clock that only moves when the policy sleeps.
type fakeTime struct {
	now   time.Time
	waits []time.Duration
}

func (f *fakeTime) policy() RetryPolicy {
	return RetryPolicy{
		Sleep: func(ctx context.Context, d time.Duration) error {
			f.waits = append(f.waits, d)
			f.now = f.now.Add(d)
			return ctx.Err()
		},
		Rand: func() float64 { return 0 },
		Now:  func() time.Time { return f.now },
	}
}

func netErr(e error) error { return &NetworkError{Op: "connecting to the API", Err: e} }

func TestRetryDelays(t *testing.T) {
	s := time.Second
	busy := &APIError{StatusCode: 529, Type: "overloaded_error"}
	cases := []struct {
		name     string
		err      error
		attempts int
		want     []time.Duration
		tries    int
	}{
		{"network", netErr(io.ErrUnexpectedEOF), 0, []time.Duration{s, 2 * s, 4 * s}, 4},
		{"busy", busy, 0, []time.Duration{2 * s, 4 * s, 8 * s}, 4},
		{"capped", busy, 7, []time.Duration{2 * s, 4 * s, 8 * s, 16 * s, 20 * s, 20 * s}, 7},
		{"retry-after is a minimum", &APIError{StatusCode: 429, RetryAfter: 7 * s}, 0, []time.Duration{7 * s, 7 * s, 8 * s}, 4},
		{"retry-after too long", &APIError{StatusCode: 429, RetryAfter: 5 * time.Minute}, 0, nil, 1},
		{"told not to", &APIError{StatusCode: 529, NoRetry: true}, 0, nil, 1},
		{"bad key", &APIError{StatusCode: 401, Type: "authentication_error"}, 0, nil, 1},
		{"never", busy, 1, nil, 1},
		// 50 s waits: a third would end after the 2-minute limit.
		{"elapsed", &APIError{StatusCode: 429, RetryAfter: 50 * s}, 0, []time.Duration{50 * s, 50 * s}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ft := &fakeTime{now: time.Unix(0, 0)}
			p := ft.policy()
			p.Attempts = tc.attempts
			tries := 0
			var told []Retry
			err := p.do(context.Background(), func() error { tries++; return tc.err }, func(r Retry) bool {
				told = append(told, r)
				return true
			})
			if tries != tc.tries || !reflect.DeepEqual(ft.waits, tc.want) {
				t.Errorf("%d tries, waits %v; want %d, %v", tries, ft.waits, tc.tries, tc.want)
			}
			if !errors.Is(err, tc.err) {
				t.Errorf("err = %v", err)
			}
			var re *RetryError
			if errors.As(err, &re) != (tc.tries > 1) || re != nil && re.Tries != tc.tries {
				t.Errorf("RetryError = %+v", re)
			}
			for i, r := range told {
				if r.Try != i+2 || r.Wait != tc.want[i] || r.Err != tc.err {
					t.Errorf("notice %d = %+v", i, r)
				}
			}
		})
	}
}

func TestRetryJitterStaysInRange(t *testing.T) {
	p := RetryPolicy{}
	for i := 0; i < 200; i++ {
		d, ok := p.delay(netErr(io.EOF), 3)
		if !ok || d < 3*time.Second || d > 4*time.Second {
			t.Fatalf("delay = %v, %v; want 3-4 s", d, ok)
		}
	}
	// Jitter never goes below what the API asked for.
	p.Rand = func() float64 { return 0.99 }
	if d, _ := p.delay(&APIError{StatusCode: 429, RetryAfter: 2 * time.Second}, 1); d < 2*time.Second {
		t.Errorf("came back after %v, before the Retry-After", d)
	}
}

func TestRetrySucceedsAndStops(t *testing.T) {
	ft := &fakeTime{}
	n := 0
	err := ft.policy().do(context.Background(), func() error {
		if n++; n < 3 {
			return netErr(io.EOF)
		}
		return nil
	}, nil)
	if err != nil || n != 3 {
		t.Errorf("err %v after %d tries", err, n)
	}

	// before can refuse.
	n = 0
	err = ft.policy().do(context.Background(), func() error { n++; return netErr(io.EOF) }, func(Retry) bool { return false })
	if err == nil || n != 1 {
		t.Errorf("err %v after %d tries, want an error after 1", err, n)
	}
}

func TestRetryCancelledWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	start := time.Now()
	err := RetryPolicy{}.do(ctx, func() error { return &APIError{StatusCode: 529} }, nil) // really sleeps
	if !errors.Is(err, context.Canceled) || Explain(err) != "Stopped." {
		t.Errorf("err = %v", err)
	}
	if time.Since(start) > time.Second {
		t.Error("the wait wasn't cut short")
	}
}

func TestRetryCancelledDuringLaterTry(t *testing.T) {
	ft := &fakeTime{}
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	err := ft.policy().do(ctx, func() error {
		if n++; n == 1 {
			return netErr(io.EOF)
		}
		cancel()
		return ctx.Err()
	}, nil)
	if Explain(err) != "Stopped." {
		t.Errorf("Explain = %q", Explain(err))
	}
}

func TestRetryDoesNotOutliveDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	n := 0
	start := time.Now()
	err := RetryPolicy{}.do(ctx, func() error { n++; return &APIError{StatusCode: 529, Type: "overloaded_error"} }, nil)
	if n != 1 || time.Since(start) > 150*time.Millisecond || !strings.Contains(Explain(err), "busy") {
		t.Errorf("%d tries in %v, %v", n, time.Since(start), err)
	}
}

func TestShouldRetryHeader(t *testing.T) {
	c := serve(t, replyWith(t, 529, "error_529.json", map[string]string{"x-should-retry": "false"}))
	if _, err := c.CreateMessage(context.Background(), validRequest()); err == nil || IsRetryable(err) {
		t.Errorf("err = %v, retryable %v", err, IsRetryable(err))
	}
}

func TestWithRetryAgainstServer(t *testing.T) {
	var calls int32
	ok, busy := fixture(t, "stream_ok.sse"), fixture(t, "error_529.json")
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch atomic.AddInt32(&calls, 1) {
		case 1:
			w.WriteHeader(529)
			w.Write(busy)
		case 2: // drop the connection without a word
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close()
		default:
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "Hello") {
				t.Errorf("retry sent body %q", b)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write(ok)
		}
	})
	ft := &fakeTime{}
	c.Retry = ft.policy()
	var m *MessageResponse
	var reasons []string
	err := c.WithRetry(context.Background(), func() (err error) {
		m, err = c.StreamMessage(context.Background(), validRequest(), nil)
		return err
	}, func(r Retry) bool { reasons = append(reasons, Reason(r.Err)); return true })
	if err != nil || m.Text() == "" || calls != 3 {
		t.Fatalf("err %v, %d calls", err, calls)
	}
	if want := []string{"Claude is busy", "The connection dropped"}; !reflect.DeepEqual(reasons, want) {
		t.Errorf("reasons %q, want %q", reasons, want)
	}
}

func TestListModelsRetriesOnce(t *testing.T) {
	for _, failures := range []int32{1, 5} {
		var calls int32
		list, busy := fixture(t, "models_list.json"), fixture(t, "error_529.json")
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if atomic.AddInt32(&calls, 1) <= failures {
				w.WriteHeader(529)
				w.Write(busy)
				return
			}
			w.Write(list)
		})
		c.Retry = (&fakeTime{}).policy()
		ms, err := c.ListModels(context.Background())
		if calls != 2 || (err == nil) != (failures == 1) || (len(ms) > 0) != (failures == 1) {
			t.Errorf("%d failures: %d calls, %d models, %v", failures, calls, len(ms), err)
		}
	}
}

func TestExplainAfterRetries(t *testing.T) {
	err := &RetryError{Tries: 4, Err: &APIError{StatusCode: 529, Type: "overloaded_error", RequestID: "req_1"}}
	first, rest, _ := strings.Cut(Explain(err), "\n")
	if !strings.HasSuffix(first, "(Tried 4 times.)") || !strings.Contains(rest, "req_1") {
		t.Errorf("Explain = %q", Explain(err))
	}
}

func TestExplainOfflineAndProxies(t *testing.T) {
	proxyRefused := &net.OpError{Op: "proxyconnect", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	cases := []struct {
		err       error
		explain   string
		reason    string
		retryable bool
	}{
		{&net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ENETUNREACH)}, "You seem to be offline", "No internet connection", true},
		{errors.New("dial tcp 1.2.3.4:443: connectex: A socket operation was attempted to an unreachable network."), "You seem to be offline", "No internet connection", true},
		{errors.New("dial tcp 1.2.3.4:443: connect: no route to host"), "You seem to be offline", "No internet connection", true},
		{&net.DNSError{Name: "api.anthropic.com", Err: "server misbehaving", IsTemporary: true}, "You're probably offline", "No internet connection", true},
		{&net.DNSError{Name: "api.anthropic.com", Err: "no such host", IsNotFound: true}, "You're probably offline", "No internet connection", false},
		{proxyRefused, "through the proxy", "The connection was refused", true},
		{errors.New("Proxy Authentication Required"), "wants a user name and password", "Couldn't connect", false},
		{tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}, "Wi-Fi login page", "Couldn't connect", false},
		{errors.New("http: server gave HTTP response to HTTPS client"), "Wi-Fi login page", "Couldn't connect", false},
		{errStreamIdle{90 * time.Second}, "timed out", "The connection timed out", true},
	}
	for _, tc := range cases {
		err := netErr(tc.err)
		if got := Explain(err); !strings.Contains(got, tc.explain) {
			t.Errorf("Explain(%v) = %q, want %q", tc.err, got, tc.explain)
		}
		if got := Reason(err); got != tc.reason {
			t.Errorf("Reason(%v) = %q, want %q", tc.err, got, tc.reason)
		}
		if got := IsRetryable(err); got != tc.retryable {
			t.Errorf("IsRetryable(%v) = %v", tc.err, got)
		}
	}
	for status, want := range map[int]string{429: "Rate limit reached", 529: "Claude is busy", 500: "The API had a problem"} {
		if got := Reason(&APIError{StatusCode: status}); got != want {
			t.Errorf("Reason(%d) = %q", status, got)
		}
	}
}

// A Wi-Fi login page answering plain HTTP on the secure port.
func TestPlainHTTPOnSecurePort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	c := &Client{APIKey: testKey, BaseURL: strings.Replace(srv.URL, "http:", "https:", 1)}
	_, err := c.CreateMessage(context.Background(), validRequest())
	if err == nil || !strings.Contains(Explain(err), "Wi-Fi login page") || IsRetryable(err) {
		t.Errorf("err = %v, Explain = %q", err, Explain(err))
	}
}

func TestUploadAllowance(t *testing.T) {
	r := validRequest()
	if d := uploadAllowance(r); d > time.Second {
		t.Errorf("small request got %v extra", d)
	}
	r.Messages = []Message{UserText(strings.Repeat("x", 40<<10))}
	if d := uploadAllowance(r); d != 10*time.Second {
		t.Errorf("40 KB got %v, want 10s", d)
	}
	r.System = strings.Repeat("x", 8<<20)
	if d := uploadAllowance(r); d != maxUploadAllowance {
		t.Errorf("8 MB got %v, want the cap", d)
	}
}

// A big message may take longer to send than the idle limit; the limit is
// back to normal once the reply starts.
func TestSlowUploadIsNotATimeout(t *testing.T) {
	ok := fixture(t, "stream_ok.sse")
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		time.Sleep(300 * time.Millisecond) // the rest of a slow upload
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write(ok)
	})
	c.StreamIdleTimeout = 100 * time.Millisecond
	if _, err := c.StreamMessage(context.Background(), validRequest(), nil); err == nil {
		t.Error("a small request should have timed out")
	}
	big := validRequest()
	big.Messages = []Message{UserText(strings.Repeat("x", 8<<10))} // 2 s extra
	if _, err := c.StreamMessage(context.Background(), big, nil); err != nil {
		t.Errorf("big request: %v", err)
	}

	c2 := serve(t, hangAfter(t, startEvent))
	c2.StreamIdleTimeout = 100 * time.Millisecond
	start := time.Now()
	if _, err := c2.StreamMessage(context.Background(), big, nil); err == nil || time.Since(start) > 1500*time.Millisecond {
		t.Errorf("silent stream ended after %v with %v; the extra time should be gone", time.Since(start), err)
	}
}

func TestNewClientTransport(t *testing.T) {
	tr, ok := New(testKey, "x").HTTPClient.Transport.(*http.Transport)
	if !ok {
		t.Fatal("no transport")
	}
	if tr.Proxy == nil || !tr.ForceAttemptHTTP2 || tr.TLSHandshakeTimeout != tlsTimeout || tr.IdleConnTimeout != idleConnTimeout {
		t.Errorf("transport settings: %+v", tr)
	}
	if tr == http.DefaultTransport {
		t.Error("changed the shared default transport")
	}
}

// After a connection problem the next try must not reuse a kept connection.
func TestRetryOpensNewConnection(t *testing.T) {
	srv := httptest.NewUnstartedServer(replyWith(t, 200, "message_ok.json", nil))
	var conns int32
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			atomic.AddInt32(&conns, 1)
		}
	}
	srv.Start()
	defer srv.Close()
	c := New(testKey, "x")
	c.BaseURL = srv.URL
	c.Retry = (&fakeTime{}).policy()
	n := 0
	err := c.WithRetry(context.Background(), func() error {
		if _, err := c.CreateMessage(context.Background(), validRequest()); err != nil {
			return err
		}
		if n++; n == 1 {
			return netErr(io.EOF)
		}
		return nil
	}, nil)
	if err != nil || atomic.LoadInt32(&conns) != 2 {
		t.Errorf("err %v, %d connections, want 2", err, conns)
	}
}
