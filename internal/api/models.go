package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ModelInfo describes one model, as returned by GET /v1/models.
type ModelInfo struct {
	// ID is what goes in MessageRequest.Model, e.g. "claude-haiku-4-5".
	ID string `json:"id"`
	// DisplayName is the human name, e.g. "Claude Haiku 4.5".
	DisplayName string `json:"display_name"`
	// CreatedAt is when the model was released. Newer models sort first.
	CreatedAt time.Time `json:"created_at"`
	// Type is always "model".
	Type string `json:"type,omitempty"`
}

// Name returns the display name, or the ID when there is none.
func (m ModelInfo) Name() string {
	if strings.TrimSpace(m.DisplayName) != "" {
		return m.DisplayName
	}
	return m.ID
}

// modelPage is one page of GET /v1/models.
type modelPage struct {
	Data    []ModelInfo `json:"data"`
	HasMore bool        `json:"has_more"`
	FirstID string      `json:"first_id"`
	LastID  string      `json:"last_id"`
}

// Limits for ListModels. The API returns at most 1000 per page; Anthropic
// lists a few dozen models, so one page is normal. maxModelPages stops a
// broken server (has_more forever) from looping without end.
const (
	modelPageSize = 1000
	maxModelPages = 10
)

// ListModels returns every model the key can use, newest first (the API's
// own order). It costs nothing and is a cheap way to check that a key works.
func (c *Client) ListModels(ctx context.Context) ([]ModelInfo, error) {
	var all []ModelInfo
	seen := make(map[string]bool)
	after := ""
	for page := 0; page < maxModelPages; page++ {
		q := url.Values{}
		q.Set("limit", strconv.Itoa(modelPageSize))
		if after != "" {
			q.Set("after_id", after)
		}
		var p modelPage
		if err := c.getJSON(ctx, "/v1/models?"+q.Encode(), &p); err != nil {
			return nil, err
		}
		for _, m := range p.Data {
			m.ID = strings.TrimSpace(m.ID)
			if m.ID == "" || seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			all = append(all, m)
		}
		if !p.HasMore || p.LastID == "" || p.LastID == after {
			return all, nil
		}
		after = p.LastID
	}
	return all, nil
}

// getJSON sends a GET request and decodes a 2xx JSON reply into out. Any
// other status becomes an *APIError.
//
// It is tried a second time if the first fails in a way that may pass. Not
// more often: callers have a saved or built-in list to fall back on, and
// waiting for that is worse than using it.
func (c *Client) getJSON(ctx context.Context, pathAndQuery string, out interface{}) error {
	once := *c
	if once.Retry.attempts() > 2 {
		once.Retry.Attempts = 2
	}
	return once.WithRetry(ctx, func() error { return c.getJSONOnce(ctx, pathAndQuery, out) }, nil)
}

func (c *Client) getJSONOnce(ctx context.Context, pathAndQuery string, out interface{}) error {
	if strings.TrimSpace(c.APIKey) == "" {
		return ErrNoAPIKey
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+pathAndQuery, nil)
	if err != nil {
		return fmt.Errorf("building request: %w", err)
	}
	c.setHeaders(req)
	req.Header.Del("content-type")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return &NetworkError{Op: "connecting to the API", Err: c.scrub(err)}
	}
	defer resp.Body.Close()
	body, rerr := readLimited(resp.Body)
	if resp.StatusCode/100 != 2 {
		return parseAPIError(resp, body)
	}
	if rerr != nil {
		return &NetworkError{Op: "reading the reply", Err: rerr}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return &DecodeError{Err: err, Snippet: snippet(body)}
	}
	return nil
}
