package cli

import (
	"fmt"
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
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path != "/v1/models":
			http.NotFound(w, r)
		case strings.Contains(key, "REJECT"):
			w.WriteHeader(http.StatusUnauthorized)
			w.Write(unauthorized)
		case status != 0:
			b, _ := os.ReadFile(filepath.Join("..", "api", "testdata", "error_"+strconv.Itoa(status)+".json"))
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
	return &api.Client{APIKey: key, BaseURL: base, UserAgent: "featherlight/test",
		HTTPClient: &http.Client{Timeout: 5 * time.Second}}
}

func (f *fakeAPI) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}
