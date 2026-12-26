package api

import "strings"

// Roles used in Message.Role.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// Stop reasons reported in MessageResponse.StopReason.
const (
	StopEndTurn      = "end_turn"
	StopMaxTokens    = "max_tokens"
	StopSequence     = "stop_sequence"
	StopToolUse      = "tool_use"
	StopPauseTurn    = "pause_turn"
	StopRefusal      = "refusal"
	StopContextLimit = "model_context_window_exceeded"
)

// ContentBlock is one piece of a message. Featherlight only sends and shows
// text blocks; other block types in a reply (for example "thinking") are kept
// so callers can ignore them without the decoder failing.
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	// Thinking holds the text of a "thinking" block (extended thinking).
	// It is shown separately and never counted as reply text.
	Thinking string `json:"thinking,omitempty"`
	// CacheControl, when set on the last block of a request's newest
	// message, asks the API to cache the prompt up to and including that
	// block (prompt caching), so the next request that starts the same way
	// pays about a tenth of the price for that part. Featherlight sets it
	// only on a copy of the message sent; it is never saved with a chat.
	CacheControl *CacheControl `json:"cache_control,omitempty"`
}

// CacheControl marks a prompt-cache breakpoint.
type CacheControl struct {
	// Type is always "ephemeral" (the 5-minute cache).
	Type string `json:"type"`
}

// Ephemeral returns the 5-minute cache marker.
func Ephemeral() *CacheControl { return &CacheControl{Type: "ephemeral"} }

// WithCacheBreakpoint returns a copy of msgs whose newest message has a
// cache breakpoint on its last content block. msgs and the blocks it holds
// are not changed.
func WithCacheBreakpoint(msgs []Message) []Message {
	out := append([]Message(nil), msgs...)
	if len(out) == 0 {
		return out
	}
	last := &out[len(out)-1]
	if len(last.Content) == 0 {
		return out
	}
	blocks := append([]ContentBlock(nil), last.Content...)
	blocks[len(blocks)-1].CacheControl = Ephemeral()
	last.Content = blocks
	return out
}

// TextBlock returns a text content block.
func TextBlock(s string) ContentBlock { return ContentBlock{Type: "text", Text: s} }

// Message is one turn of a conversation.
type Message struct {
	Role    string         `json:"role"`
	Content []ContentBlock `json:"content"`
}

// UserText returns a user message holding the text s.
func UserText(s string) Message {
	return Message{Role: RoleUser, Content: []ContentBlock{TextBlock(s)}}
}

// AssistantText returns an assistant message holding the text s.
func AssistantText(s string) Message {
	return Message{Role: RoleAssistant, Content: []ContentBlock{TextBlock(s)}}
}

// MessageRequest is the body of POST /v1/messages.
type MessageRequest struct {
	Model         string    `json:"model"`
	MaxTokens     int       `json:"max_tokens"`
	Messages      []Message `json:"messages"`
	System        string    `json:"system,omitempty"`
	Temperature   *float64  `json:"temperature,omitempty"`
	StopSequences []string  `json:"stop_sequences,omitempty"`
	// Stream is set by CreateMessageStream and cleared by CreateMessage;
	// callers don't need to set it.
	Stream bool `json:"stream,omitempty"`
}

// Usage is the token count the API reports for one request.
type Usage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens,omitempty"`
}

// MessageResponse is a complete (non-streamed) reply.
type MessageResponse struct {
	ID           string         `json:"id"`
	Type         string         `json:"type"`
	Role         string         `json:"role"`
	Model        string         `json:"model"`
	Content      []ContentBlock `json:"content"`
	StopReason   string         `json:"stop_reason"`
	StopSequence string         `json:"stop_sequence,omitempty"`
	Usage        Usage          `json:"usage"`

	// RequestID is the request-id response header, useful in bug reports.
	RequestID string `json:"-"`
}

// Text joins the text blocks of the reply.
func (r *MessageResponse) Text() string {
	var b strings.Builder
	for _, c := range r.Content {
		if c.Type == "text" {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// StopNote returns a short plain-English note when the reply ended early for
// a reason the user should know about, or "" when it finished normally.
func (r *MessageResponse) StopNote() string {
	switch r.StopReason {
	case StopMaxTokens:
		return "The reply was cut off because it reached the length limit (max tokens)."
	case StopContextLimit:
		return "The reply was cut off because the conversation is too long for this model. Start a new chat or remove old messages."
	case StopRefusal:
		return "Claude declined to answer this request."
	case StopPauseTurn:
		return "Claude paused before finishing. Ask it to continue."
	}
	return ""
}
