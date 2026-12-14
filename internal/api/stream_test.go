package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// streamWith serves an SSE body. chunk > 0 writes it that many bytes at a
// time with a flush after each write, the way a slow link delivers it.
func streamWith(t *testing.T, body []byte, chunk int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("request-id", "req_stream_test")
		w.WriteHeader(http.StatusOK)
		if chunk <= 0 {
			w.Write(body)
			return
		}
		f := w.(http.Flusher)
		for len(body) > 0 {
			n := chunk
			if n > len(body) {
				n = len(body)
			}
			if _, err := w.Write(body[:n]); err != nil {
				return
			}
			f.Flush()
			body = body[n:]
		}
	}
}

// collect reads a whole stream and returns the events and joined text.
func collect(t *testing.T, s *Stream) ([]StreamEvent, string) {
	t.Helper()
	var evs []StreamEvent
	var text strings.Builder
	for s.Next() {
		ev := s.Event()
		evs = append(evs, ev)
		text.WriteString(ev.Text)
	}
	return evs, text.String()
}

const okText = "Hello! Old laptops still work — café ☕ and emoji 👋.\nSecond line."

func TestStreamSendsCorrectRequest(t *testing.T) {
	body := fixture(t, "stream_ok.sse")
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("accept"); got != "text/event-stream" {
			t.Errorf("accept = %q, want text/event-stream", got)
		}
		if got := r.Header.Get("x-api-key"); got != testKey {
			t.Errorf("x-api-key not sent")
		}
		var req map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("bad body: %v", err)
		}
		if req["stream"] != true {
			t.Errorf("stream = %v, want true", req["stream"])
		}
		streamWith(t, body, 0)(w, r)
	})
	s, err := c.CreateMessageStream(context.Background(), validRequest())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	collect(t, s)
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestStreamOK(t *testing.T) {
	ok := fixture(t, "stream_ok.sse")
	variants := map[string][]byte{
		"LF":   ok,
		"CRLF": []byte(strings.ReplaceAll(string(ok), "\n", "\r\n")),
		"CR":   []byte(strings.ReplaceAll(string(ok), "\n", "\r")),
		"BOM":  append([]byte("\xEF\xBB\xBF"), ok...),
	}
	for name, body := range variants {
		for _, chunk := range []int{0, 1, 7} {
			t.Run(name, func(t *testing.T) {
				c := serve(t, streamWith(t, body, chunk))
				s, err := c.CreateMessageStream(context.Background(), validRequest())
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				evs, text := collect(t, s)
				if err := s.Err(); err != nil {
					t.Fatalf("Err = %v", err)
				}
				if text != okText {
					t.Errorf("streamed text = %q, want %q", text, okText)
				}
				m := s.Message()
				if m.Text() != okText {
					t.Errorf("Message().Text() = %q", m.Text())
				}
				if m.ID != "msg_01StreamFixture0000000001" || m.Model != "claude-haiku-4-5" || m.Role != "assistant" {
					t.Errorf("message fields = %+v", m)
				}
				if m.StopReason != StopEndTurn || m.StopNote() != "" {
					t.Errorf("stop reason = %q", m.StopReason)
				}
				if m.Usage.InputTokens != 12 || m.Usage.OutputTokens != 21 {
					t.Errorf("usage = %+v, want 12 in / 21 out", m.Usage)
				}
				if m.RequestID != "req_stream_test" {
					t.Errorf("request id = %q", m.RequestID)
				}
				var types []string
				for _, e := range evs {
					types = append(types, e.Type)
				}
				want := "message_start content_block_start content_block_delta content_block_delta " +
					"content_block_delta content_block_delta content_block_stop message_delta"
				if got := strings.Join(types, " "); got != want {
					t.Errorf("events = %s\nwant      %s", got, want)
				}
				if evs[1].BlockType != "text" || evs[len(evs)-1].StopReason != StopEndTurn {
					t.Errorf("event details wrong: %+v", evs)
				}
				// After the end, Next stays false and Close is harmless.
				if s.Next() || s.Close() != nil || s.Err() != nil {
					t.Error("stream should stay finished")
				}
			})
		}
	}
}

func TestStreamMatchesNonStreamedShape(t *testing.T) {
	// A finished stream must give the same kind of reply CreateMessage
	// does, so chat history code can treat them alike.
	c := serve(t, streamWith(t, fixture(t, "stream_ok.sse"), 0))
	m, err := c.StreamMessage(context.Background(), validRequest(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != "message" || len(m.Content) != 1 || m.Content[0].Type != "text" || m.Content[0].Text != okText {
		t.Errorf("reply = %+v", m)
	}
}

func TestStreamMessageCallback(t *testing.T) {
	c := serve(t, streamWith(t, fixture(t, "stream_ok.sse"), 3))
	var parts []string
	m, err := c.StreamMessage(context.Background(), validRequest(), func(s string) { parts = append(parts, s) })
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 4 || strings.Join(parts, "") != okText || m.Text() != okText {
		t.Errorf("parts = %q", parts)
	}
}

func TestStreamThinkingAndUnknownEvents(t *testing.T) {
	c := serve(t, streamWith(t, fixture(t, "stream_thinking.sse"), 0))
	s, err := c.CreateMessageStream(context.Background(), validRequest())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evs, text := collect(t, s)
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	if text != "2 + 2 = 4." {
		t.Errorf("text = %q", text)
	}
	var thinking string
	for _, e := range evs {
		thinking += e.Thinking
		if e.Type == "future_event_type" || e.Type == EventPing {
			t.Errorf("event %q should not reach the caller", e.Type)
		}
	}
	if thinking != "The user wants 2+2. That is 4." {
		t.Errorf("thinking = %q", thinking)
	}
	m := s.Message()
	if len(m.Content) != 2 || m.Content[0].Type != "thinking" || m.Content[0].Thinking != thinking || m.Content[0].Text != "" {
		t.Errorf("content = %+v", m.Content)
	}
	if m.Text() != "2 + 2 = 4." {
		t.Errorf("Text() must skip thinking, got %q", m.Text())
	}
	if m.Usage.InputTokens != 30 || m.Usage.OutputTokens != 40 || m.Usage.CacheReadInputTokens != 8 {
		t.Errorf("usage = %+v", m.Usage)
	}
}

func TestStreamMaxTokens(t *testing.T) {
	c := serve(t, streamWith(t, fixture(t, "stream_max_tokens.sse"), 0))
	m, err := c.StreamMessage(context.Background(), validRequest(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.StopReason != StopMaxTokens || !strings.Contains(m.StopNote(), "length limit") {
		t.Errorf("stop = %q, note %q", m.StopReason, m.StopNote())
	}
}

func TestStreamErrorEventKeepsPartialReply(t *testing.T) {
	c := serve(t, streamWith(t, fixture(t, "stream_error_overloaded.sse"), 5))
	var got string
	m, err := c.StreamMessage(context.Background(), validRequest(), func(s string) { got += s })
	var ae *APIError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %T %v, want *APIError", err, err)
	}
	if !ae.InStream || ae.Type != "overloaded_error" || ae.StatusCode != 0 || ae.RequestID != "req_stream_test" {
		t.Errorf("APIError = %+v", ae)
	}
	if !IsRetryable(err) {
		t.Error("overloaded mid-stream should be retryable")
	}
	msg := Explain(err)
	if !strings.Contains(msg, "stopped part-way") || !strings.Contains(msg, "busy") {
		t.Errorf("Explain = %q", msg)
	}
	if !strings.Contains(err.Error(), "during the reply") {
		t.Errorf("Error() = %q", err.Error())
	}
	if got != "Here is the first part" || m == nil || m.Text() != got {
		t.Errorf("partial reply lost: streamed %q, message %+v", got, m)
	}
	assertNoKey(t, msg, err.Error())
}

func TestStreamCutOff(t *testing.T) {
	c := serve(t, streamWith(t, fixture(t, "stream_cut.sse"), 0))
	m, err := c.StreamMessage(context.Background(), validRequest(), nil)
	var ne *NetworkError
	if !errors.As(err, &ne) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %T %v, want NetworkError wrapping ErrUnexpectedEOF", err, err)
	}
	if !IsRetryable(err) {
		t.Error("a dropped stream should be retryable")
	}
	if msg := Explain(err); !strings.Contains(msg, "dropped") {
		t.Errorf("Explain = %q", msg)
	}
	if m.Text() != "The connection dropped right" {
		t.Errorf("partial text = %q", m.Text())
	}
	if m.StopReason != "" {
		t.Errorf("a cut-off reply has no stop reason, got %q", m.StopReason)
	}
}

func TestStreamBadJSON(t *testing.T) {
	c := serve(t, streamWith(t, fixture(t, "stream_bad_json.sse"), 0))
	_, err := c.StreamMessage(context.Background(), validRequest(), nil)
	var de *DecodeError
	if !errors.As(err, &de) {
		t.Fatalf("err = %T %v, want *DecodeError", err, err)
	}
	if IsRetryable(err) {
		t.Error("a malformed stream should not be retried")
	}
}

func TestStreamMalformedEvents(t *testing.T) {
	cases := map[string]string{
		"message_start without message": `{"type":"message_start"}`,
		"block start without block":     `{"type":"content_block_start","index":0}`,
		"negative index":                `{"type":"content_block_delta","index":-1,"delta":{"type":"text_delta","text":"x"}}`,
		"huge index":                    `{"type":"content_block_delta","index":99999999,"delta":{"type":"text_delta","text":"x"}}`,
		"delta not an object":           `{"type":"content_block_delta","index":0,"delta":"x"}`,
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			c := serve(t, streamWith(t, []byte("data: "+data+"\n\n"), 0))
			_, err := c.StreamMessage(context.Background(), validRequest(), nil)
			var de *DecodeError
			if !errors.As(err, &de) {
				t.Fatalf("err = %T %v, want *DecodeError", err, err)
			}
		})
	}
}

func TestStreamHTTPErrorBeforeStart(t *testing.T) {
	c := serve(t, replyWith(t, 429, "error_429.json", map[string]string{"retry-after": "20"}))
	s, err := c.CreateMessageStream(context.Background(), validRequest())
	if s != nil {
		t.Fatal("no stream expected")
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.StatusCode != 429 || ae.InStream || ae.RetryAfter != 20*time.Second {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(Explain(err), "20 seconds") {
		t.Errorf("Explain = %q", Explain(err))
	}
}

func TestStreamNotAnEventStream(t *testing.T) {
	// Captive Wi-Fi portals answer 200 with an HTML page.
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html><body>Please log in to Hotel Wi-Fi</body></html>")
	})
	_, err := c.CreateMessageStream(context.Background(), validRequest())
	var de *DecodeError
	if !errors.As(err, &de) || !strings.Contains(de.Snippet, "Hotel Wi-Fi") {
		t.Fatalf("err = %v, want DecodeError with the page", err)
	}
	if !strings.Contains(Explain(err), "captive Wi-Fi") {
		t.Errorf("Explain = %q", Explain(err))
	}
}

func TestStreamValidationAndNoKey(t *testing.T) {
	c := &Client{BaseURL: "http://127.0.0.1:1"}
	if _, err := c.CreateMessageStream(context.Background(), validRequest()); !errors.Is(err, ErrNoAPIKey) {
		t.Errorf("err = %v, want ErrNoAPIKey", err)
	}
	c.APIKey = testKey
	if _, err := c.CreateMessageStream(context.Background(), MessageRequest{}); err == nil {
		t.Error("want a validation error")
	} else if _, ok := err.(*ValidationError); !ok {
		t.Errorf("err = %T, want *ValidationError", err)
	}
}

// hangAfter serves prefix then waits until the request is cancelled or the
// test ends, like a connection that silently died.
func hangAfter(t *testing.T, prefix string) http.HandlerFunc {
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, prefix)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-done:
		}
	}
}

const startEvent = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_x\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"m\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n" +
	"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"partial\"}}\n\n"

func TestStreamIdleTimeout(t *testing.T) {
	c := serve(t, hangAfter(t, startEvent))
	c.StreamIdleTimeout = 150 * time.Millisecond
	// A short total timeout on the HTTP client must not cut a stream.
	c.HTTPClient = &http.Client{Timeout: 50 * time.Millisecond}
	start := time.Now()
	m, err := c.StreamMessage(context.Background(), validRequest(), nil)
	if el := time.Since(start); el < 100*time.Millisecond || el > 5*time.Second {
		t.Errorf("gave up after %v", el)
	}
	var ne *NetworkError
	if !errors.As(err, &ne) || !isTimeout(err) {
		t.Fatalf("err = %T %v, want a timeout NetworkError", err, err)
	}
	if !IsRetryable(err) || !strings.Contains(Explain(err), "timed out") {
		t.Errorf("retryable=%v explain=%q", IsRetryable(err), Explain(err))
	}
	if m.Text() != "partial" {
		t.Errorf("partial text = %q", m.Text())
	}
	if c.HTTPClient.Timeout != 50*time.Millisecond {
		t.Error("the caller's HTTP client was modified")
	}
}

func TestStreamIdleTimeoutBeforeHeaders(t *testing.T) {
	done := make(chan struct{})
	defer close(done)
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		select { // never answer
		case <-r.Context().Done():
		case <-done:
		}
	})
	c.StreamIdleTimeout = 100 * time.Millisecond
	_, err := c.CreateMessageStream(context.Background(), validRequest())
	if !isTimeout(err) || !strings.Contains(Explain(err), "timed out") {
		t.Fatalf("err = %v, want a timeout", err)
	}
}

func TestStreamPingsKeepItAlive(t *testing.T) {
	// Pings arrive more often than the idle limit, so a slow reply that
	// takes several times the limit still finishes.
	ok := fixture(t, "stream_ok.sse")
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		for i := 0; i < 6; i++ {
			io.WriteString(w, "event: ping\ndata: {\"type\":\"ping\"}\n\n")
			f.Flush()
			time.Sleep(40 * time.Millisecond)
		}
		w.Write(ok)
	})
	c.StreamIdleTimeout = 120 * time.Millisecond
	m, err := c.StreamMessage(context.Background(), validRequest(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Text() != okText {
		t.Errorf("text = %q", m.Text())
	}
}

func TestStreamCancel(t *testing.T) {
	c := serve(t, hangAfter(t, startEvent))
	ctx, cancel := context.WithCancel(context.Background())
	s, err := c.CreateMessageStream(ctx, validRequest())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !s.Next() || s.Event().Type != EventMessageStart {
		t.Fatal("want message_start first")
	}
	if !s.Next() || s.Event().Text != "partial" {
		t.Fatal("want the partial text")
	}
	cancel() // the user pressed Ctrl-C
	if s.Next() {
		t.Fatal("Next should stop after cancel")
	}
	if !errors.Is(s.Err(), context.Canceled) || Explain(s.Err()) != "Stopped." {
		t.Errorf("Err = %v (%q)", s.Err(), Explain(s.Err()))
	}
	if IsRetryable(s.Err()) {
		t.Error("a cancelled stream must not be retried")
	}
	if s.Message().Text() != "partial" {
		t.Errorf("partial text = %q", s.Message().Text())
	}
}

func TestStreamCloseEarly(t *testing.T) {
	c := serve(t, hangAfter(t, startEvent))
	s, err := c.CreateMessageStream(context.Background(), validRequest())
	if err != nil {
		t.Fatal(err)
	}
	s.Next()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s.Next() || s.Err() != nil {
		t.Errorf("after Close: Next should be false and Err nil, got %v", s.Err())
	}
}

func TestStreamMessageIsACopy(t *testing.T) {
	c := serve(t, streamWith(t, fixture(t, "stream_ok.sse"), 0))
	s, err := c.CreateMessageStream(context.Background(), validRequest())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Next() // message_start
	s.Next() // content_block_start
	s.Next() // "Hello"
	snap := s.Message()
	collect(t, s)
	if snap.Text() != "Hello" {
		t.Errorf("snapshot changed under the caller: %q", snap.Text())
	}
}

func TestInStreamErrorExplainOther(t *testing.T) {
	e := &APIError{InStream: true, Type: "weird_error", Message: "something odd"}
	msg := Explain(e)
	if !strings.Contains(msg, "stopped part-way") || !strings.Contains(msg, "something odd") || strings.Contains(msg, "HTTP 0") {
		t.Errorf("Explain = %q", msg)
	}
	if e.Retryable() {
		t.Error("unknown in-stream error should not be retryable")
	}
}
