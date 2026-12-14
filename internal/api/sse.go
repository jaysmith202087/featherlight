package api

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
)

// Limits that stop a broken or hostile server from making the parser hold
// unbounded memory. Real Messages API events are a few hundred bytes.
const (
	maxSSELine  = 1 << 20 // one line
	maxSSEEvent = 4 << 20 // all data lines of one event
)

// sseEvent is one server-sent event.
type sseEvent struct {
	Name string // the "event:" field; "message" when the server sent none
	Data string // the "data:" lines joined with "\n"
	ID   string // the last "id:" field seen
}

// errSSETooLarge is returned when a line or event is over the limits above.
var errSSETooLarge = errors.New("server-sent event too large")

// sseReader parses a text/event-stream body as described in the WHATWG HTML
// standard ("Server-sent events", section 9.2.6): lines end in CRLF, LF or a
// lone CR; lines starting with ':' are comments; a blank line dispatches the
// event; one space after the field's colon is dropped; a leading byte-order
// mark is ignored; an unfinished event at the end of the stream is dropped.
type sseReader struct {
	sc     *bufio.Scanner
	first  bool
	lastID string
}

func newSSEReader(r io.Reader) *sseReader {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), maxSSELine)
	sc.Split(scanSSELines)
	return &sseReader{sc: sc, first: true}
}

// Next returns the next event. It returns io.EOF when the stream ends
// cleanly; an event that wasn't finished with a blank line is discarded.
func (p *sseReader) Next() (sseEvent, error) {
	var (
		name    string
		data    bytes.Buffer
		hasData bool
	)
	for p.sc.Scan() {
		line := p.sc.Bytes()
		if p.first {
			line = bytes.TrimPrefix(line, []byte("\xEF\xBB\xBF"))
			p.first = false
		}
		if len(line) == 0 {
			if !hasData {
				name = "" // spec: an event without data is not dispatched
				continue
			}
			b := data.Bytes()
			b = b[:len(b)-1] // drop the final "\n"
			if name == "" {
				name = "message"
			}
			return sseEvent{Name: name, Data: string(b), ID: p.lastID}, nil
		}
		if line[0] == ':' {
			continue // comment, used by some servers as a keep-alive
		}
		field, value := line, []byte(nil)
		if i := bytes.IndexByte(line, ':'); i >= 0 {
			field, value = line[:i], line[i+1:]
			if len(value) > 0 && value[0] == ' ' {
				value = value[1:]
			}
		}
		switch string(field) {
		case "event":
			name = string(value)
		case "data":
			if data.Len()+len(value)+1 > maxSSEEvent {
				return sseEvent{}, errSSETooLarge
			}
			data.Write(value)
			data.WriteByte('\n')
			hasData = true
		case "id":
			if bytes.IndexByte(value, 0) < 0 {
				p.lastID = string(value)
			}
		}
		// "retry" and unknown fields are ignored: Featherlight never
		// reconnects a stream on its own (a reply can't be resumed).
	}
	if err := p.sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return sseEvent{}, fmt.Errorf("%w: a line is over %d KB", errSSETooLarge, maxSSELine>>10)
		}
		return sseEvent{}, err
	}
	return sseEvent{}, io.EOF
}

// scanSSELines is a bufio.SplitFunc that splits on "\r\n", "\n" or a lone
// "\r", returning lines without their terminator.
func scanSSELines(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		if data[i] == '\n' {
			return i + 1, data[:i], nil
		}
		// A '\r': need the next byte to know whether it is "\r\n".
		if i+1 < len(data) {
			if data[i+1] == '\n' {
				return i + 2, data[:i], nil
			}
			return i + 1, data[:i], nil
		}
		if atEOF {
			return i + 1, data[:i], nil
		}
		return 0, nil, nil // ask for more data
	}
	if atEOF {
		// Final line without a terminator: return it so the scanner
		// finishes, but it can't complete an event (no blank line follows).
		return len(data), data, nil
	}
	return 0, nil, nil
}
