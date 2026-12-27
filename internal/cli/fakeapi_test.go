package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
)

// testNow is the clock used by CLI tests.
var testNow = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

// fakeAPI is a local stand-in for api.anthropic.com. CLI tests must use it
// (via Env.NewClient) so they never go online. It serves the recorded model
// list; keys containing "REJECT" get a 401, and setting down makes every
// request fail as if offline.
type fakeAPI struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	calls  int
	keys   []string
	down   bool
	status int // when non-zero, reply with this status and error_<status>.json
	// failMessages makes the next N messages requests fail with a 529
	// (overloaded), then requests succeed again.
	failMessages int

	// Messages endpoint. stream (default stream_ok.sse) and message
	// (default message_ok.json) name the recorded fixtures served for
	// streamed and plain requests; bodies holds every request body sent.
	stream  string
	message string
	bodies  [][]byte
	// block, when set, makes a streamed reply send its first event and then
	// wait until the request is cancelled (to test Ctrl-C).
	block bool
	// blockMessages and blockStart make only the next N streamed replies
	// hang: after the first text (blockMessages) or before any event
	// (blockStart). blocked, when not nil, gets a value each time a reply
	// starts hanging.
	blockMessages int
	blockStart    int
	blocked       chan struct{}
	// refuseCache answers any messages request that asks for prompt
	// caching with a 400 (error_400_cache.json), like an API that doesn't
	// take cache_control.
	refuseCache bool

	// attempts is how many times clients try a request. The default, 1,
	// never retries, so tests of a failure see it at once. waits records
	// the pauses between tries (they aren't really waited out); onWait, if
	// set, is called during each and may return an error to end it.
	attempts int
	waits    []time.Duration
	onWait   func(ctx context.Context) error
	// failStatus is the status failMessages uses (0: 529).
	failStatus int
	// cutBeforeText makes the next N streamed replies end right after their
	// first event, before any text.
	cutBeforeText int
}

// retry is the retry policy of the clients handed out.
func (f *fakeAPI) retry() api.RetryPolicy {
	n := f.attempts
	if n == 0 {
		n = 1
	}
	return api.RetryPolicy{Attempts: n, Sleep: func(ctx context.Context, d time.Duration) error {
		f.mu.Lock()
		f.waits = append(f.waits, d)
		f.mu.Unlock()
		if f.onWait != nil {
			return f.onWait(ctx)
		}
		return ctx.Err()
	}}
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{t: t}
	list, err := os.ReadFile(filepath.Join("..", "api", "testdata", "models_list.json"))
	if err != nil {
		t.Fatal(err)
	}
	unauthorized, err := os.ReadFile(filepath.Join("..", "api", "testdata", "error_401.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls++
		key := r.Header.Get("x-api-key")
		f.keys = append(f.keys, key)
		status := f.status
		if r.URL.Path == "/v1/messages" && f.failMessages > 0 {
			f.failMessages--
			status = 529
			if f.failStatus != 0 {
				status = f.failStatus
			}
			f.bodies = append(f.bodies, nil)
		}
		f.mu.Unlock()
		if r.URL.Path == "/v1/messages" && r.Method == http.MethodPost && status == 0 && !strings.Contains(key, "REJECT") {
			f.serveMessage(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path != "/v1/models" && r.URL.Path != "/v1/messages":
			http.NotFound(w, r)
		case strings.Contains(key, "REJECT"):
			w.WriteHeader(http.StatusUnauthorized)
			w.Write(unauthorized)
		case status != 0:
			name := "error_" + strconv.Itoa(status) + ".json"
			if status == http.StatusNotFound {
				name = "error_404_model.json"
			}
			b, _ := os.ReadFile(filepath.Join("..", "api", "testdata", name))
			w.WriteHeader(status)
			w.Write(b)
		default:
			w.Write(list)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// TestMain stops any test from reaching the internet by mistake: requests
// sent through http.DefaultTransport to anything but this machine fail.
func TestMain(m *testing.M) {
	base := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		h := r.URL.Hostname()
		if h != "127.0.0.1" && h != "localhost" && h != "::1" {
			return nil, fmt.Errorf("test tried to reach %s; use the fake API", h)
		}
		return base.RoundTrip(r)
	})
	os.Exit(m.Run())
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// client is an Env.NewClient that talks to the fake.
func (f *fakeAPI) client(key string) *api.Client {
	f.mu.Lock()
	down := f.down
	f.mu.Unlock()
	base := f.srv.URL
	if down {
		// Nothing listens on port 1: the connection is refused at once.
		base = "http://127.0.0.1:1"
	}
	return &api.Client{APIKey: key, BaseURL: base, UserAgent: "featherlight/test", Retry: f.retry(),
		HTTPClient: &http.Client{Timeout: 5 * time.Second}}
}

func (f *fakeAPI) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// serveMessage answers POST /v1/messages from the recorded fixtures.
func (f *fakeAPI) serveMessage(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Errorf("fake API: reading body: %v", err)
		return
	}
	var req struct {
		Stream bool `json:"stream"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		f.t.Errorf("fake API: bad request body: %v", err)
	}
	f.mu.Lock()
	f.bodies = append(f.bodies, body)
	if f.refuseCache && strings.Contains(string(body), "cache_control") {
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write(f.fixture("error_400_cache.json"))
		return
	}
	stream, message, block := f.stream, f.message, f.block
	early := false
	if req.Stream && f.blockStart > 0 {
		f.blockStart--
		early = true
	} else if req.Stream && f.blockMessages > 0 {
		f.blockMessages--
		block = true
	}
	cut := req.Stream && f.cutBeforeText > 0
	if cut {
		f.cutBeforeText--
	}
	blocked := f.blocked
	f.mu.Unlock()
	if !req.Stream {
		if message == "" {
			message = "message_ok.json"
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(f.fixture(message))
		return
	}
	if stream == "" {
		stream = "stream_ok.sse"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	data := f.fixture(stream)
	if cut {
		data = data[:strings.Index(string(data), "\n\n")+2]
	}
	if block || early {
		// Send events up to the first text delta (or none), then hang.
		if !early {
			i := strings.Index(string(data), "event: content_block_delta")
			j := strings.Index(string(data[i:]), "\n\n")
			w.Write(data[:i+j+2])
		}
		w.(http.Flusher).Flush()
		if blocked != nil {
			blocked <- struct{}{}
		}
		<-r.Context().Done()
		return
	}
	w.Write(data)
}

func (f *fakeAPI) fixture(name string) []byte {
	b, err := os.ReadFile(filepath.Join("..", "api", "testdata", name))
	if err != nil {
		f.t.Errorf("fake API: %v", err) // not Fatal: this runs on the server's goroutine
	}
	return b
}

// body returns the i-th messages request body (0-based), decoded. Requests
// failed by failMessages have a nil body.
func (f *fakeAPI) body(t *testing.T, i int) map[string]interface{} {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if i >= len(f.bodies) {
		t.Fatalf("want request %d, only %d were sent", i, len(f.bodies))
	}
	var m map[string]interface{}
	if f.bodies[i] == nil {
		return nil
	}
	if err := json.Unmarshal(f.bodies[i], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// lastBody returns the last messages request body, decoded.
func (f *fakeAPI) lastBody(t *testing.T) map[string]interface{} {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.bodies) == 0 {
		t.Fatal("no messages request was sent")
	}
	var m map[string]interface{}
	if err := json.Unmarshal(f.bodies[len(f.bodies)-1], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (f *fakeAPI) messageCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.bodies)
}
