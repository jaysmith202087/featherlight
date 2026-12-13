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

Streaming (`stream: true`) arrives on Day 4 and reuses the same request,
headers and error handling.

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
limits, overload, 5xx, timeouts, dropped connections). Day 15 builds retries
with backoff on top of it.

## Keeping the key safe

- The key is sent only in the `x-api-key` header.
- `Client` prints as `sk-ant-…ABCD` with `%v`, `%+v` and `%#v`.
- Transport errors are scrubbed in case anything echoes the key back.
- Tests use a fake key and fail if it appears in any error or message.

## Tests

`go test ./internal/api` serves the replies in `internal/api/testdata/` from a
local `httptest` server, covering success, every documented error type, an
HTML proxy page, oversized replies, refused connections, timeouts,
cancellation and an untrusted TLS certificate. No test touches the network.
