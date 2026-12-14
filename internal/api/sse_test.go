package api

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

func readAllSSE(t *testing.T, r io.Reader) ([]sseEvent, error) {
	t.Helper()
	p := newSSEReader(r)
	var out []sseEvent
	for {
		ev, err := p.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out = append(out, ev)
	}
}

func TestSSEParserSpecCases(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []sseEvent
	}{
		{"simple", "event: a\ndata: 1\n\n", []sseEvent{{Name: "a", Data: "1"}}},
		{"default name", "data: x\n\n", []sseEvent{{Name: "message", Data: "x"}}},
		{"multi-line data", "data: one\ndata: two\ndata:\n\n", []sseEvent{{Name: "message", Data: "one\ntwo\n"}}},
		{"no space after colon", "event:b\ndata:v\n\n", []sseEvent{{Name: "b", Data: "v"}}},
		{"only one space dropped", "data:  two spaces\n\n", []sseEvent{{Name: "message", Data: " two spaces"}}},
		{"colon in value", "data: {\"a\":\"b:c\"}\n\n", []sseEvent{{Name: "message", Data: `{"a":"b:c"}`}}},
		{"comments ignored", ": keep-alive\ndata: x\n: another\n\n", []sseEvent{{Name: "message", Data: "x"}}},
		{"field without colon", "data\n\n", []sseEvent{{Name: "message", Data: ""}}},
		{"event without data is not dispatched", "event: lonely\n\ndata: y\n\n", []sseEvent{{Name: "message", Data: "y"}}},
		{"unknown fields ignored", "retry: 1000\nfoo: bar\ndata: z\n\n", []sseEvent{{Name: "message", Data: "z"}}},
		{"id remembered", "id: 7\ndata: a\n\ndata: b\n\n", []sseEvent{{Name: "message", Data: "a", ID: "7"}, {Name: "message", Data: "b", ID: "7"}}},
		{"id with NUL ignored", "id: 1\ndata: a\n\nid: x\x00y\ndata: b\n\n", []sseEvent{{Name: "message", Data: "a", ID: "1"}, {Name: "message", Data: "b", ID: "1"}}},
		{"CRLF endings", "event: a\r\ndata: 1\r\n\r\n", []sseEvent{{Name: "a", Data: "1"}}},
		{"CR endings", "event: a\rdata: 1\r\r", []sseEvent{{Name: "a", Data: "1"}}},
		{"mixed endings", "event: a\r\ndata: 1\rdata: 2\n\r\n", []sseEvent{{Name: "a", Data: "1\n2"}}},
		{"leading BOM", "\xEF\xBB\xBFevent: a\ndata: 1\n\n", []sseEvent{{Name: "a", Data: "1"}}},
		{"unfinished event dropped", "data: done\n\ndata: half", []sseEvent{{Name: "message", Data: "done"}}},
		{"unfinished event without newline dropped", "data: done\n\nevent: x\ndata: y\n", []sseEvent{{Name: "message", Data: "done"}}},
		{"name resets between events", "event: a\ndata: 1\n\ndata: 2\n\n", []sseEvent{{Name: "a", Data: "1"}, {Name: "message", Data: "2"}}},
		{"blank lines between events", "\n\n\ndata: 1\n\n\n\n", []sseEvent{{Name: "message", Data: "1"}}},
		{"empty stream", "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Whole, and one byte per Read, which splits "\r\n" pairs and
			// multi-byte characters across reads.
			for _, r := range []io.Reader{strings.NewReader(tc.in), iotest.OneByteReader(strings.NewReader(tc.in))} {
				got, err := readAllSSE(t, r)
				if err != nil {
					t.Fatalf("error: %v", err)
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("got %#v\nwant %#v", got, tc.want)
				}
			}
		})
	}
}

func TestSSELineTooLong(t *testing.T) {
	in := "data: " + strings.Repeat("x", maxSSELine+10) + "\n\n"
	_, err := readAllSSE(t, strings.NewReader(in))
	if !errors.Is(err, errSSETooLarge) {
		t.Fatalf("got %v, want errSSETooLarge", err)
	}
}

func TestSSEEventTooLarge(t *testing.T) {
	line := "data: " + strings.Repeat("y", 1000) + "\n"
	in := strings.Repeat(line, maxSSEEvent/1000+10) + "\n"
	_, err := readAllSSE(t, strings.NewReader(in))
	if !errors.Is(err, errSSETooLarge) {
		t.Fatalf("got %v, want errSSETooLarge", err)
	}
}

func TestSSEReadErrorIsReturned(t *testing.T) {
	boom := errors.New("boom")
	r := io.MultiReader(strings.NewReader("data: 1\n\ndata: 2"), iotest.ErrReader(boom))
	got, err := readAllSSE(t, r)
	if len(got) != 1 || got[0].Data != "1" {
		t.Fatalf("got events %#v", got)
	}
	if !errors.Is(err, boom) {
		t.Fatalf("got %v, want boom", err)
	}
}
