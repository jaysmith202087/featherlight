package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestListModels(t *testing.T) {
	var gotReq *http.Request
	body := fixture(t, "models_list.json")
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotReq = r
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	})
	models, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotReq.Method != http.MethodGet || gotReq.URL.Path != "/v1/models" {
		t.Errorf("request %s %s", gotReq.Method, gotReq.URL.Path)
	}
	if gotReq.URL.Query().Get("limit") != "1000" {
		t.Errorf("limit = %q", gotReq.URL.Query().Get("limit"))
	}
	if gotReq.Header.Get("x-api-key") != testKey || gotReq.Header.Get("anthropic-version") != APIVersion {
		t.Error("auth headers missing")
	}
	if len(models) != 5 {
		t.Fatalf("got %d models", len(models))
	}
	m := models[1]
	if m.ID != "claude-haiku-4-5-20251001" || m.Name() != "Claude Haiku 4.5" {
		t.Errorf("model = %+v", m)
	}
	if want := time.Date(2025, 10, 15, 0, 0, 0, 0, time.UTC); !m.CreatedAt.Equal(want) {
		t.Errorf("created_at = %v", m.CreatedAt)
	}
}

func TestListModelsPages(t *testing.T) {
	pages := map[string][]byte{"": fixture(t, "models_page1.json"), "claude-haiku-4-5-20251001": fixture(t, "models_page2.json")}
	calls := 0
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		b, ok := pages[r.URL.Query().Get("after_id")]
		if !ok {
			http.Error(w, "bad after_id", 400)
			return
		}
		w.Write(b)
	})
	models, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("calls = %d", calls)
	}
	var ids []string
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	if got := strings.Join(ids, ","); got != "claude-sonnet-4-5-20250929,claude-haiku-4-5-20251001,claude-3-5-haiku-20241022" {
		t.Errorf("ids = %s", got)
	}
}

func TestListModelsStopsOnEndlessPages(t *testing.T) {
	calls := 0
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		// Always claims more, with a new last_id each time.
		w.Write([]byte(`{"data":[{"id":"m` + strings.Repeat("x", calls) + `"}],"has_more":true,"last_id":"m` + strings.Repeat("x", calls) + `"}`))
	})
	models, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != maxModelPages || len(models) != maxModelPages {
		t.Errorf("calls = %d, models = %d", calls, len(models))
	}
}

func TestListModelsErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		file   string
		check  func(error) bool
	}{
		{"bad key", 401, "error_401.json", func(err error) bool {
			var ae *APIError
			return errors.As(err, &ae) && ae.StatusCode == 401 && strings.Contains(Explain(err), "not accepted")
		}},
		{"overloaded", 529, "error_529.json", IsRetryable},
		{"proxy page", 502, "proxy_502.html", func(err error) bool {
			var ae *APIError
			return errors.As(err, &ae) && ae.Message == ""
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := serve(t, replyWith(t, tc.status, tc.file, nil))
			_, err := c.ListModels(context.Background())
			if err == nil || !tc.check(err) {
				t.Fatalf("err = %v", err)
			}
			if strings.Contains(err.Error(), testKey) || strings.Contains(Explain(err), testKey) {
				t.Fatal("key leaked")
			}
		})
	}
}

func TestListModelsNotJSON(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>Sign in to the hotel Wi-Fi</html>"))
	})
	_, err := c.ListModels(context.Background())
	var de *DecodeError
	if !errors.As(err, &de) {
		t.Fatalf("err = %v", err)
	}
}

func TestListModelsNoKey(t *testing.T) {
	c := &Client{BaseURL: "http://127.0.0.1:1"}
	if _, err := c.ListModels(context.Background()); !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("err = %v", err)
	}
}

func TestListModelsCancelled(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.ListModels(ctx); err == nil {
		t.Fatal("expected an error")
	}
}

func TestModelInfoName(t *testing.T) {
	if (ModelInfo{ID: "x"}).Name() != "x" {
		t.Error("Name should fall back to ID")
	}
}
