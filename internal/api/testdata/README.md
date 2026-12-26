# API test fixtures

Sample Messages API replies used by the tests in this package. They follow the
response and error shapes documented at
https://docs.anthropic.com/en/api/messages and
https://docs.anthropic.com/en/api/errors. Tests serve them from a local
`httptest` server; nothing here calls the live API.

Replace or add fixtures with replies captured from the live API when a
release check runs with a real key (see docs/TESTING.md once it exists).
Strip request IDs and never commit a key.

## Streams (`*.sse`)

Streamed replies (`"stream": true`) in the `text/event-stream` format, following
https://docs.anthropic.com/en/docs/build-with-claude/streaming. Tests serve them
whole, one byte at a time, and with CRLF or CR line endings.

| File | What it covers |
|---|---|
| `stream_ok.sse` | A normal reply with a ping, multi-byte UTF-8 and emoji, a newline inside a delta, and usage in `message_delta`. |
| `stream_unpriced.sse` | `stream_ok.sse` from a made-up model (`claude-future-9`) that has no price, for the cost meter. |
| `stream_cached.sse` | `stream_ok.sse` with prompt-cache usage (4,000 tokens read, 300 written), for context management and cache savings. |
| `stream_thinking.sse` | A thinking block (with a signature delta) before the text, an unknown future event type, and cache usage. |
| `stream_max_tokens.sse` | A reply cut off at the length limit. |
| `stream_error_overloaded.sse` | An `error` event part-way through. |
| `stream_cut.sse` | A connection that drops mid-event, with no `message_stop`. |
| `stream_bad_json.sse` | An event whose data isn't JSON. |

## Models list (`models_*.json`)

Replies from `GET /v1/models`
(https://docs.anthropic.com/en/api/models-list), used by `ListModels` and the
model picker.

| File | What it covers |
|---|---|
| `models_list.json` | One page of five models, including an older model with extra fields the client must ignore. |
| `models_page1.json`, `models_page2.json` | Two pages joined with `after_id`; one model appears on both pages and must be listed once. |

## Errors (`error_*.json`)

Error bodies from https://docs.anthropic.com/en/api/errors, named by HTTP
status. `error_400_cache.json` is the kind of 400 an account, model or proxy
that doesn't accept `cache_control` returns; chats then retry without prompt
caching.
