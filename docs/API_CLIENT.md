# The API client (`internal/api`)

Featherlight talks to Anthropic's
[Messages API](https://docs.anthropic.com/en/api/messages) with a small client
written on the standard library (`net/http`, `encoding/json`). There is no SDK:
that keeps the binary small, lets it build with Go 1.20 for Windows 7 and old
macOS, and leaves nothing to fetch at build time.

## Using it

```go
c := api.New(key, "featherlight/"+version.Version)
resp, err := c.CreateMessage(ctx, api.MessageRequest{
	Model:     "claude-haiku-4-5",
	MaxTokens: 1024,
	Messages:  []api.Message{api.UserText("Hello")},
})
if err != nil {
	fmt.Fprintln(os.Stderr, api.Explain(err)) // plain English, never the key
	return
}
fmt.Println(resp.Text())
if note := resp.StopNote(); note != "" {
	fmt.Println(note) // e.g. the reply hit the length limit
}
```

## Streaming

Streamed replies show text as Claude writes it, which matters on slow links:
the first words arrive in a second or two instead of after the whole reply.

```go
reply, err := c.StreamMessage(ctx, req, func(text string) {
	fmt.Print(text) // print each piece as it arrives
})
if err != nil {
	// reply still holds whatever arrived before the error
	fmt.Fprintln(os.Stderr, api.Explain(err))
}
```

For more control (thinking text, block boundaries, the stop reason as it
arrives), read the stream yourself:

```go
s, err := c.CreateMessageStream(ctx, req) // errors before the reply starts
if err != nil { ... }
defer s.Close()
for s.Next() {
	ev := s.Event() // ev.Type, ev.Text, ev.Thinking, ev.StopReason, ev.Index
	fmt.Print(ev.Text)
}
err = s.Err()          // nil when the reply finished normally
reply := s.Message()   // the reply so far; complete when err == nil
```

How it behaves:

- **Same errors as CreateMessage before the reply starts** (bad key, rate
  limit, no network). A `200` that isn't `text/event-stream` (a captive Wi-Fi
  page, a proxy) is a `*DecodeError`.
- **Errors part-way through** come from `Err()`. An `error` event from the API
  (for example `overloaded_error`) is an `*APIError` with `InStream: true` and
  `StatusCode: 0`; `Explain` starts with "The reply stopped part-way." A
  connection that closes before `message_stop` is a `*NetworkError` wrapping
  `io.ErrUnexpectedEOF`. Both are `IsRetryable`.
- **The partial reply is kept.** `Message()` always returns what has arrived
  (a copy), so the chat can show or save a cut-off answer.
- **No total timeout; an idle timeout instead.** A long reply on a slow link
  can take minutes, so the HTTP client's `Timeout` is ignored for streams.
  If nothing at all arrives for `Client.StreamIdleTimeout` (default 90 s, plus
  extra time at first for a big request), the stream fails with a timeout. The API sends `ping` events while Claude is
  thinking, which keeps a healthy stream alive.
- **Ctrl-C:** cancel the context. `Err()` is `context.Canceled`, `Explain`
  says "Stopped.", and it is never retryable.
- **Thinking** (`thinking_delta`) goes to `ContentBlock.Thinking`, never into
  `Text()`. Pings, signature, tool and citation deltas, and event types added
  to the API later are skipped without error.

The server-sent-events parser (`sse.go`) follows the HTML standard: lines end
in LF, CRLF or a lone CR; `:` lines are comments; several `data:` lines join
with newlines; one space after the colon is dropped; a leading byte-order mark
is ignored; an event not ended by a blank line is dropped. A single line over
1 MB or an event over 4 MB is refused, so a broken server can't exhaust memory
on a 1 GB laptop.

## Errors

Every error the client returns is one of:

| Type | Meaning |
|---|---|
| `ErrNoAPIKey` | No key set — nothing was sent. |
| `*ValidationError` | The request had an obvious mistake (no model, no messages, first message not from the user…) — nothing was sent. |
| `*APIError` | The API answered with a non-2xx status. Has `StatusCode`, `Type`, `Message`, `RequestID`, `RetryAfter`. |
| `*NetworkError` | No proper HTTP reply: DNS, refused, timeout, TLS/certificate, dropped connection. |
| `*DecodeError` | A 2xx reply that wasn't the expected JSON (often a proxy or captive Wi-Fi page). |
| `context.Canceled` | The user stopped the request. |

`api.Explain(err)` turns any of these into one or two sentences that say what
happened and what to do. Certificate problems get special care because they are
common on old systems: an expired certificate usually means the computer's
clock is wrong, and an unknown authority usually means outdated root
certificates (Windows 7) or an HTTPS-inspecting antivirus.

`api.IsRetryable(err)` reports whether waiting and trying again may help (rate
limits, overload, 5xx, timeouts, dropped connections). A reply with
`x-should-retry: false` never is. `api.Reason(err)` is a few-word version of
`Explain` for progress notes.

## Retries

`CreateMessage` and `CreateMessageStream` make one request each. Wrap them in
`WithRetry` to send again after failures that may pass:

```go
err := c.WithRetry(ctx, func() (err error) {
	reply, err = c.StreamMessage(ctx, req, show)
	return err
}, func(r api.Retry) bool {
	// Called before each wait. Return false to give up, for example
	// because part of the reply has already been shown.
	fmt.Printf("%s, trying again in %s\n", api.Reason(r.Err), r.Wait)
	return !shown
})
```

`Client.Retry` (a `RetryPolicy`) sets the number of tries; its zero value is
the normal policy: 4 tries, doubling waits with jitter, `Retry-After`
respected up to a minute, no new try after 2 minutes. When all tries fail the
last error comes back inside a `*RetryError`, and `Explain` adds "(Tried 4
times.)". `ListModels` retries once by itself. Tests set `Sleep`, `Rand` and
`Now` so nothing really waits. What users see: [NETWORK.md](NETWORK.md).

## Keeping the key safe

- The key is sent only in the `x-api-key` header.
- `Client` prints as `sk-ant-...ABCD` with `%v`, `%+v` and `%#v`.
- Transport errors are scrubbed in case anything echoes the key back.
- Tests use a fake key and fail if it appears in any error or message.

## Tests

`go test ./internal/api` serves the replies in `internal/api/testdata/` from a
local `httptest` server, covering success, every documented error type, an
HTML proxy page, oversized replies, refused connections, timeouts,
cancellation and an untrusted TLS certificate. Streaming tests serve the
recorded streams in `testdata/*.sse` whole, one byte at a time and with CRLF
or CR line endings, and cover error events, dropped and silent connections,
cancellation and malformed events. No test touches the network.
