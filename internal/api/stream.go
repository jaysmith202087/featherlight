package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"sync"
	"time"
)

// DefaultStreamIdleTimeout is how long a streamed reply may go without
// sending a single byte before Featherlight gives up. The API sends "ping"
// events while Claude is thinking, so a long silence means the connection is
// dead (common on flaky Wi-Fi and mobile hotspots). There is no limit on the
// total length of a streamed reply.
const DefaultStreamIdleTimeout = 90 * time.Second

// Event types sent by the Messages API when streaming.
const (
	EventMessageStart      = "message_start"
	EventContentBlockStart = "content_block_start"
	EventContentBlockDelta = "content_block_delta"
	EventContentBlockStop  = "content_block_stop"
	EventMessageDelta      = "message_delta"
	EventMessageStop       = "message_stop"
	EventPing              = "ping"
	EventError             = "error"
)

// StreamEvent is one step of a streamed reply, as returned by Stream.Event.
// Pings and event types Featherlight doesn't know are not returned.
type StreamEvent struct {
	// Type is the API's event type, e.g. EventContentBlockDelta.
	Type string
	// Index is the content block the event is about (block events only).
	Index int
	// BlockType is the type of block Index, e.g. "text" or "thinking".
	BlockType string
	// Text is new reply text (text_delta events). Print it as it comes.
	Text string
	// Thinking is new thinking text (thinking_delta events).
	Thinking string
	// StopReason is set on the message_delta event near the end.
	StopReason string
}

// Stream is a streamed reply. Read it like a bufio.Scanner:
//
//	s, err := c.CreateMessageStream(ctx, req)
//	if err != nil { ... }
//	defer s.Close()
//	for s.Next() {
//		fmt.Print(s.Event().Text)
//	}
//	if err := s.Err(); err != nil { ... }
//	reply := s.Message()
//
// Message is usable at any point, including after an error, and holds what
// has arrived so far — so a reply cut off by a dropped connection isn't lost.
type Stream struct {
	body   io.ReadCloser
	sse    *sseReader
	ctx    context.Context // the caller's context
	cancel context.CancelFunc
	idle   *idleTimer

	msg  MessageResponse
	ev   StreamEvent
	err  error
	done bool
}

// CreateMessageStream sends req with streaming turned on and returns as soon
// as the API starts answering. Errors before the reply starts (bad key, rate
// limit, no network…) are returned here, exactly as from CreateMessage;
// errors part-way through come from Stream.Err.
//
// The client's HTTPClient total timeout does not apply to streams; instead
// the stream fails if nothing arrives for StreamIdleTimeout (longer at first
// when there is a lot to send).
func (c *Client) CreateMessageStream(ctx context.Context, req MessageRequest) (*Stream, error) {
	req.Stream = true
	sctx, cancel := context.WithCancel(ctx)
	idle := newIdleTimer(c.streamIdleTimeout(), uploadAllowance(req), cancel)

	hc := *c.httpClient() // shallow copy so the caller's client is untouched
	hc.Timeout = 0
	resp, err := c.postWith(sctx, &hc, "/v1/messages", req)
	if err != nil {
		idle.stop()
		cancel()
		return nil, idle.wrap(ctx, err)
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if ct != "text/event-stream" {
		b, _ := readLimited(resp.Body)
		resp.Body.Close()
		idle.stop()
		cancel()
		return nil, &DecodeError{
			Err:     fmt.Errorf("expected a stream (text/event-stream) but got %q", resp.Header.Get("Content-Type")),
			Snippet: snippet(b),
		}
	}
	s := &Stream{
		body:   resp.Body,
		sse:    newSSEReader(idle.reader(resp.Body)),
		ctx:    ctx,
		cancel: cancel,
		idle:   idle,
	}
	s.msg.RequestID = resp.Header.Get("request-id")
	return s, nil
}

// StreamMessage is a convenience wrapper: it streams the reply, calls onText
// (if not nil) with each new piece of text, and returns the finished reply.
// On error it still returns what arrived before the error, so callers can
// show or keep a partial answer.
func (c *Client) StreamMessage(ctx context.Context, req MessageRequest, onText func(string)) (*MessageResponse, error) {
	s, err := c.CreateMessageStream(ctx, req)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	for s.Next() {
		if t := s.Event().Text; t != "" && onText != nil {
			onText(t)
		}
	}
	return s.Message(), s.Err()
}

func (c *Client) streamIdleTimeout() time.Duration {
	if c.StreamIdleTimeout > 0 {
		return c.StreamIdleTimeout
	}
	return DefaultStreamIdleTimeout
}

// Next reads the next event. It returns false at the end of the reply or on
// error; check Err to tell which.
func (s *Stream) Next() bool {
	if s.done {
		return false
	}
	for {
		raw, err := s.sse.Next()
		if err != nil {
			s.finish(s.readError(err))
			return false
		}
		ev, ok, err := s.apply(raw)
		if err != nil {
			s.finish(err)
			return false
		}
		if s.done {
			return false // message_stop: s.finish already called
		}
		if ok {
			s.ev = ev
			return true
		}
	}
}

// Event returns the event read by the last successful call to Next.
func (s *Stream) Event() StreamEvent { return s.ev }

// Err returns the error that ended the stream, or nil if the reply finished
// normally (or Next hasn't returned false yet).
func (s *Stream) Err() error { return s.err }

// Message returns the reply as assembled so far. After Next returns false
// with a nil Err it is the complete reply, the same as CreateMessage gives.
func (s *Stream) Message() *MessageResponse {
	m := s.msg
	m.Content = append([]ContentBlock(nil), s.msg.Content...)
	return &m
}

// Close stops the stream and releases the connection. It is safe to call
// more than once and after the stream has finished.
func (s *Stream) Close() error {
	if !s.done {
		s.finish(nil)
	}
	return nil
}

func (s *Stream) finish(err error) {
	s.done = true
	s.err = err
	s.ev = StreamEvent{}
	s.idle.stop()
	s.cancel()
	s.body.Close()
}

// readError turns a failure to read the next event into a client error.
func (s *Stream) readError(err error) error {
	if err == io.EOF {
		// The connection closed before message_stop: the reply is
		// incomplete. Wrapping io.ErrUnexpectedEOF makes Explain say the
		// connection dropped and IsRetryable say yes.
		return &NetworkError{Op: "receiving the reply", Err: fmt.Errorf("stream ended before the reply was complete: %w", io.ErrUnexpectedEOF)}
	}
	if errors.Is(err, errSSETooLarge) {
		return &DecodeError{Err: err}
	}
	return s.idle.wrap(s.ctx, &NetworkError{Op: "receiving the reply", Err: err})
}

// wire types for the JSON in each event's data.
type (
	streamPayload struct {
		Type         string           `json:"type"`
		Index        int              `json:"index"`
		Message      *MessageResponse `json:"message"`
		ContentBlock *ContentBlock    `json:"content_block"`
		Delta        json.RawMessage  `json:"delta"`
		Usage        *Usage           `json:"usage"`
		Error        *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	blockDelta struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking string `json:"thinking"`
	}
	messageDelta struct {
		StopReason   string `json:"stop_reason"`
		StopSequence string `json:"stop_sequence"`
	}
)

// apply folds one raw event into the message being assembled. It returns the
// event to hand to the caller, or ok=false for events the caller doesn't see.
func (s *Stream) apply(raw sseEvent) (ev StreamEvent, ok bool, err error) {
	var p streamPayload
	if err := json.Unmarshal([]byte(raw.Data), &p); err != nil {
		return ev, false, &DecodeError{Err: fmt.Errorf("bad %s event: %v", raw.Name, err), Snippet: snippet([]byte(raw.Data))}
	}
	typ := p.Type
	if typ == "" {
		typ = raw.Name
	}
	bad := func(what string) error {
		return &DecodeError{Err: fmt.Errorf("%s event without %s", typ, what), Snippet: snippet([]byte(raw.Data))}
	}
	ev = StreamEvent{Type: typ, Index: p.Index}

	switch typ {
	case EventMessageStart:
		if p.Message == nil {
			return ev, false, bad("message")
		}
		rid := s.msg.RequestID
		s.msg = *p.Message
		s.msg.RequestID = rid
		s.msg.Content = append([]ContentBlock(nil), p.Message.Content...)
		return ev, true, nil

	case EventContentBlockStart:
		if p.ContentBlock == nil {
			return ev, false, bad("content_block")
		}
		b := s.block(p.Index)
		if b == nil {
			return ev, false, bad("a valid index")
		}
		*b = *p.ContentBlock
		ev.BlockType = b.Type
		return ev, true, nil

	case EventContentBlockDelta:
		var d blockDelta
		if len(p.Delta) == 0 || json.Unmarshal(p.Delta, &d) != nil {
			return ev, false, bad("a readable delta")
		}
		b := s.block(p.Index)
		if b == nil {
			return ev, false, bad("a valid index")
		}
		switch d.Type {
		case "text_delta":
			if b.Type == "" {
				b.Type = "text"
			}
			b.Text += d.Text
			ev.Text = d.Text
		case "thinking_delta":
			if b.Type == "" {
				b.Type = "thinking"
			}
			b.Thinking += d.Thinking
			ev.Thinking = d.Thinking
		default:
			// signature_delta, input_json_delta (tools), citations_delta…:
			// not used by Featherlight.
			return ev, false, nil
		}
		ev.BlockType = b.Type
		return ev, true, nil

	case EventContentBlockStop:
		if b := s.block(p.Index); b != nil {
			ev.BlockType = b.Type
		}
		return ev, true, nil

	case EventMessageDelta:
		var d messageDelta
		if len(p.Delta) > 0 {
			if err := json.Unmarshal(p.Delta, &d); err != nil {
				return ev, false, bad("a readable delta")
			}
		}
		if d.StopReason != "" {
			s.msg.StopReason = d.StopReason
		}
		if d.StopSequence != "" {
			s.msg.StopSequence = d.StopSequence
		}
		if p.Usage != nil {
			s.msg.Usage.merge(*p.Usage)
		}
		ev.StopReason = d.StopReason
		return ev, true, nil

	case EventMessageStop:
		s.finish(nil)
		return ev, false, nil

	case EventError:
		e := &APIError{InStream: true, RequestID: s.msg.RequestID}
		if p.Error != nil {
			e.Type, e.Message = p.Error.Type, p.Error.Message
		}
		return ev, false, e
	}
	// ping, and event types added to the API after this was written.
	return ev, false, nil
}

// maxBlocks bounds the content block index a server can make us allocate.
const maxBlocks = 1024

// block returns content block i, growing the list if needed, or nil if i is
// out of range.
func (s *Stream) block(i int) *ContentBlock {
	if i < 0 || i >= maxBlocks {
		return nil
	}
	for len(s.msg.Content) <= i {
		s.msg.Content = append(s.msg.Content, ContentBlock{})
	}
	return &s.msg.Content[i]
}

// merge copies the non-zero counts from a message_delta usage. Output tokens
// there are a running total, not an increment.
func (u *Usage) merge(d Usage) {
	if d.InputTokens != 0 {
		u.InputTokens = d.InputTokens
	}
	if d.OutputTokens != 0 {
		u.OutputTokens = d.OutputTokens
	}
	if d.CacheCreationInputTokens != 0 {
		u.CacheCreationInputTokens = d.CacheCreationInputTokens
	}
	if d.CacheReadInputTokens != 0 {
		u.CacheReadInputTokens = d.CacheReadInputTokens
	}
}

// idleTimer cancels a stream's context when no bytes arrive for d, or for
// first until the first bytes come.
type idleTimer struct {
	d     time.Duration
	first time.Duration // the first wait; 0 once something arrived
	mu    sync.Mutex
	t     *time.Timer
	fired bool
}

func newIdleTimer(d, extra time.Duration, cancel context.CancelFunc) *idleTimer {
	it := &idleTimer{d: d, first: d + extra}
	it.t = time.AfterFunc(d+extra, func() {
		it.mu.Lock()
		it.fired = true
		it.mu.Unlock()
		cancel()
	})
	return it
}

func (it *idleTimer) reset() {
	it.mu.Lock()
	if !it.fired {
		it.first = 0
		it.t.Reset(it.d)
	}
	it.mu.Unlock()
}

func (it *idleTimer) stop() { it.t.Stop() }

// waited is how long the timer waited before it fired.
func (it *idleTimer) waited() time.Duration {
	it.mu.Lock()
	defer it.mu.Unlock()
	if it.first > 0 {
		return it.first
	}
	return it.d
}

func (it *idleTimer) hasFired() bool {
	it.mu.Lock()
	defer it.mu.Unlock()
	return it.fired
}

// wrap replaces the error caused by our own cancellation with a timeout
// error, and the error caused by the caller's cancellation with ctx.Err(),
// so Explain says "timed out" or "Stopped." rather than something confusing.
func (it *idleTimer) wrap(ctx context.Context, err error) error {
	if it.hasFired() {
		return &NetworkError{Op: "waiting for the reply", Err: errStreamIdle{it.waited()}}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (it *idleTimer) reader(r io.Reader) io.Reader { return idleReader{r, it} }

type idleReader struct {
	r  io.Reader
	it *idleTimer
}

func (r idleReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.it.reset()
	}
	return n, err
}

// errStreamIdle reports a stream that went silent. Timeout() makes Explain
// and IsRetryable treat it like any other network timeout.
type errStreamIdle struct{ d time.Duration }

func (e errStreamIdle) Error() string {
	return "no data received for " + humanDuration(e.d)
}
func (e errStreamIdle) Timeout() bool { return true }
