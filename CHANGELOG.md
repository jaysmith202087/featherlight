# Changelog

All notable changes to Featherlight are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- `featherlight serve`: a local web server on 127.0.0.1 that opens in your
  browser (`--port`, `--no-browser`). It opens only with the
  link shown in the window, which has a new random code each time, and it
  refuses requests from other web sites. See docs/WEB.md.

- Chatting on the web page, with plain forms and no JavaScript: replies are
  written in the background while the page reloads itself, and can be stopped;
  a message that fails goes back in the box; a double click sends once. Save,
  New chat and Stop ask before an unsaved chat is lost. Uses the same settings,
  trimming, caching, retries, cost estimates and spending cap as the terminal.

- A layout for the web page that suits small screens (1024x600 and up, and
  narrow windows too): one 3.5 KB stylesheet written for browsers as old as
  Internet Explorer 8, no web fonts, no images.

## [0.2.0-beta] - 2026-12-29

The terminal chat: conversations with streaming, saved chats, file
attachments, cost estimates, and automatic retries. The first release meant
for people other than developers; start with docs/GETTING_STARTED.md.

### Fixed

- `/save <name>` on an autosaved chat could delete the chat when the new name
  was the same file: only upper/lower case changed (Windows, macOS), or the
  path went through a link.
- After a message failed or was stopped before a reply, older messages that
  had been trimmed to make room for it stayed trimmed. Claude now sees them
  again with the next message.
- `/export <name>` after `/load` could replace the previous chat's export
  without asking.
- Quotes around a chat name (`/save "Trip plans"`) no longer end up in the
  file name.
- `featherlight chats open` and `chats show` take names with spaces without
  quotes; `chat --resume` says to add them.
- A line over 1 MB from a script or the Windows console is refused with a
  note instead of being cut and sent.
- `/cost` no longer counts a request that failed before using any tokens as a
  reply.

### Added

- docs/GETTING_STARTED.md, from download to first chat for non-programmers,
  and an index of the guides (docs/README.md).

- `/attach <file>` in chat: send text files with your next message (up to
  256 KB each, 10 files or 512 KB per message). Shows the size, estimated
  tokens and price first; old encodings are converted; folders, devices,
  binary files and the API key file are refused, with advice for PDF, Word,
  spreadsheet and picture files. `/detach` removes them.
- Pasting several lines on Linux and macOS makes one message, sent when you
  press Enter (bracketed paste); Alt-Enter starts a new line. `/paste` does
  the same on Windows and in old terminals: end with `/end`.
- `/retry` sends the last failed message again.
- Saved chats and Markdown exports show attached files by name. The size
  limit for saved chats is now 32 MB (was 8 MB), and a chat over it is
  refused when saving instead of when opening.
- A chat entry over 262,144 characters is no longer cut silently: it is held,
  with a note.

- Flaky-network handling (docs/NETWORK.md): `ask` and chat messages are sent
  again, up to 4 tries, after dropped or timed-out connections, rate limits,
  overload and server errors, with growing waits (or the wait the API asks
  for, up to a minute). The `...` marker shows the reason and the wait;
  Ctrl-C stops it. Never once part of a reply is on screen.
  `ask --retries N` changes the number (0: never). The model list and the
  key check in `setup` try twice.
- Clearer messages for being offline, Wi-Fi login pages, and proxies that
  don't answer or want a password; "(Tried 4 times.)" after the last try.
- Time limits suited to slow machines and links: 20 s to connect, 30 s for the
  secure handshake, extra time for big messages on slow uplinks, unused
  connections closed after a minute, and a new connection after any network
  problem.
- `ask` replies that were stopped or cut off now count towards the month's
  estimated spending, as they already did in chats.

- Context management for long chats (`internal/trim`, docs/CONTEXT.md): a
  token budget (default 32,000) past which the oldest exchanges stop being
  sent, trimmed in pairs down to three quarters of the budget so trims are
  rare; messages stay on screen and in saved chats. Token counts are local
  estimates corrected with the API's real counts after each reply. The
  newest message is always sent (with a note if it alone is over budget).
- Prompt caching in chats: the newest message of each request carries a
  `cache_control` breakpoint, so the conversation so far is read back at
  about a tenth of the price on the next message. If the API refuses it,
  the message is resent without caching and caching stays off for that chat.
  `ask` doesn't cache (a single request gains nothing).
- `/context [size]` in chat (aliases `/ctx`, `/budget`): what is sent, the
  budget, last reply's cache use and estimated savings; `/context 20000`,
  `20k`, `off`, `default` change the budget for this chat.
- `featherlight setup --context <tokens>|default|off` and `--cache on|off`
  (`context_budget`, `prompt_cache_off` in config.json), both shown by
  `setup --show`. The cost line shows cached tokens: `(5,312 in (5,000 from
  cache), 210 out, ...)`.

- Cost meter (`internal/cost`): every reply is priced from the token counts
  Claude reports and a price list (built in, copied from Anthropic's pricing
  page on 2026-12-25; longest-prefix match on model IDs; prompt-cache and
  Haiku 5.5 long-prompt prices). A dim `(1,204 in, 310 out, about $0.0028)`
  line after each reply in an interactive chat (`featherlight cost --line
  off` hides it); `/cost` shows session totals, the last reply, the model's
  prices and this month's total; `ask --usage` adds the estimate.
- `featherlight cost`: this month's and earlier months' estimated spending
  (kept as totals only in `spending.json`), `--prices` (the price list),
  `--edit-prices` (creates `prices.json`, laid over the built-in prices,
  with line-numbered errors and a fallback to built-in prices), `--cap
  DOLLARS|off`, `--line on|off`, `--reset`.
- Monthly spending cap (`spending_cap_usd`): a warning at 80% and at 100%;
  once reached, an interactive chat holds the next message until it is sent
  again. `setup --show` shows the cap and the cost line setting.
- Saved chats: `featherlight chats` lists them (newest first, with size;
  `--all`), `chats show <chat>` prints one as Markdown, `chats export <chat>
  [file]` writes a `.md` copy, `chats open <chat>` / `chats continue` carry
  on. `featherlight chat --resume <number, name or path>` and `--continue`
  (newest) open a saved chat at start-up (`--model`/`--system` override the
  saved ones). `/export [name or path]` in a chat (alias `/md`), `/resume`
  as an alias of `/load`.
- Markdown export (`internal/chats.Markdown`): title, model and dates,
  instructions as a quote, one heading per message; control characters
  removed and unclosed code fences closed; CRLF line ends on Windows so
  Notepad on Windows 7 shows it properly.
- Autosave, off by default: `featherlight setup --autosave on|off` (shown
  by `setup --show`) saves every chat after each reply; `/save <name>`
  renames an autosaved chat instead of copying it; a failing autosave is
  reported once and the chat goes on.

- Chat commands: `/new` (start over), `/model` (list models, or switch for
  this chat), `/save [name or path]` and `/load [number, name or path]`
  (keep conversations as JSON files in the settings folder's `chats` folder
  and carry on later), `/clear` (clear the screen, also on the Windows 7
  console), `/cost` (tokens used since starting and for the last reply),
  plus `/help` and `/quit`. Aliases (`/reset`, `/open`, `/cls`, `/usage`),
  any case, "Did you mean" for typos, and `//` to send a message starting
  with `/`. `/new` and `/load` ask before dropping unsaved changes; `/save`
  asks before replacing a different saved chat. docs/CHAT.md, docs/CHATS.md.
- `internal/chats`: versioned chat file format with strict checks, atomic
  private writes, safe cross-platform file names, case-insensitive lookup.
- `featherlight setup --show` prints the saved-chats folder.

- Interactive chat: run `featherlight` (or `featherlight chat`) and type.
  The whole conversation is sent with each message, so follow-up questions
  work. Options `--model`, `--max-tokens`, `--system`; `/help` and `/quit`
  (also `/exit`, `/bye`, `/q`). A failed reply drops that exchange so the
  conversation stays valid, and Up brings the message back to resend. Piped
  input sends one message per line and prints only the replies.
  docs/CHAT.md.
- Line editor for Linux and macOS terminals (`internal/lineedit`): arrow
  keys, Home/End, word moves and deletes, Ctrl-U/K/W/T/L, Up/Down history,
  correct cursor placement for accented, CJK and emoji text, sideways
  scrolling for long lines, and no per-key redraw during a paste. On Windows
  the console's own line editing (which works on Windows 7) is used.
- `internal/term`: raw mode (`MakeRaw`) and terminal width (`Width`) for
  Linux and macOS.
- Ctrl-C while Claude is replying in a chat stops just that reply and brings
  the prompt back. The part already shown stays in the conversation; if
  nothing had arrived, the message is dropped and Up brings it back.
- Replies on a terminal (chat and `ask`) are wrapped at spaces to the window
  width, with hanging indents for lists and indented lines; ``` code blocks
  are never wrapped. `...` shows until the first words arrive. Control
  characters (terminal escape codes) in a reply are removed before it is
  shown on a terminal. Pipes and files still get the exact text.
- Colors in chat (`You:`, `Claude:`, errors) where the terminal supports
  them: Linux/macOS terminals, the Windows 10+ console (ANSI support turned
  on while Featherlight runs), Windows Terminal, ANSICON and ConEmu. Plain
  text on the Windows 7/8 console, in pipes and with `TERM=dumb`.
  `FEATHERLIGHT_COLOR=auto|always|never`, `NO_COLOR` and a `color` setting
  in `config.json`; `setup --show` reports the result. docs/TERMINAL.md.
- On the classic Windows console, characters in replies that it can't draw
  (emoji; with the Windows 7 raster font, anything outside the code page)
  are shown as look-alikes (`--`, `"`, `...`, `e`) instead of `?`.
- Reply wrapping now knows the window width on Windows too.
- Piped text for `ask -` and chat may be UTF-16 (PowerShell 5) or in the
  legacy code page (Notepad's "ANSI"); it is converted to UTF-8 with a note.
  Binary input is refused. New `internal/textin`.

### Changed

- Masked API keys and Featherlight's own messages use plain ASCII (`...`
  instead of `…`) so they show correctly on every console.

- Running `featherlight` with no arguments starts a chat instead of showing
  help.

## [0.1.0-alpha] - 2026-12-19

First alpha: save your key, choose a model, and ask one-shot questions from
the terminal. Not yet tested against the live API by the automated build
(tests use recorded replies); please report problems.

### Added

- `featherlight ask "question"`: asks Claude one question and streams the
  reply to the terminal. Options `--model`, `--max-tokens`, `--system`,
  `--no-stream` and `--usage` (token counts on stderr), placed before or after
  the question. A `-` reads piped text (UTF-8, up to 1 MB) and adds it after
  the question; with no words the pipe is the question. Ctrl-C stops a reply
  and keeps what arrived (exit code 130); length-limit, refusal and partial
  replies are explained; a retired model suggests `featherlight models
  --refresh`. With a saved model, `ask` makes no extra network call.
  docs/ASK.md.
- Repository setup: Go module, MIT license, README, contributing guide, code
  of conduct, security policy, Makefile and CI (gofmt, vet, tests).
- `featherlight help` and `featherlight version` (version, commit, build date,
  Go version, OS/arch, and whether it is a legacy or modern build).
- `scripts/gate.sh`: the pre-merge quality gate (gofmt, vet, tests on Go 1.20
  and current Go, cross-builds for all eight targets).
- Two pinned toolchains in `toolchains.env`: legacy Go 1.20.14 and modern
  Go 1.27.5. `scripts/setup-go.sh` installs either; `make toolchains` both.
- CI builds and tests both flavors from the pins, uploads the release
  binaries as artifacts, and runs a non-blocking canary on the newest Go.
- Legacy builds for Apple Silicon Macs on macOS 11–12
  (`featherlight-darwin-arm64-legacy`).
- `featherlight version` says which computers the build is for and warns
  on legacy builds that Go 1.20 gets no security fixes.
- `internal/toolchain`: the release target matrix and a test that keeps
  go.mod, the Makefile, the gate and CI in step with it.
- docs/BUILDING.md.
- `internal/api`: a Messages API client written with plain `net/http`
  (no SDK). Sends `x-api-key` and `anthropic-version: 2023-06-01`, checks
  requests before sending, caps reply size at 8 MB, and never puts the API
  key in errors or printed values.
- Plain-English error messages (`api.Explain`) for every API error type
  (bad key, no credit, rate limit with the wait time, overload, unknown
  model, too large, server errors) and for network trouble common on old
  laptops: untrusted or expired certificates (wrong clock), DNS failure,
  timeouts, refused or dropped connections — including the Windows wording.
- `api.IsRetryable` marks which errors are worth retrying (used on Day 15).
- Streaming replies: `Client.CreateMessageStream` (a `Next`/`Event`/`Err`
  reader) and `Client.StreamMessage` (callback per piece of text). A
  server-sent-events parser that follows the HTML standard (LF, CRLF or CR
  line endings, comments, multi-line data, byte-order mark), with size limits.
- Streams keep the partial reply when they stop early, report mid-stream
  `error` events and dropped connections as retryable, and give up after
  90 seconds of silence (pings keep a slow reply alive) instead of using a
  total timeout. Thinking blocks are collected separately from reply text.
- `featherlight setup`: a wizard that asks for the API key with typing
  hidden (Linux, macOS and the Windows 7+ console, standard library only),
  checks it looks like a key (and tidies pasted quotes, spaces and
  `ANTHROPIC_API_KEY=` prefixes), and saves it. `--show` prints the settings
  folder and the masked key in use, `--key-stdin` saves a piped key for
  scripts, and `--forget-key` deletes it. A key given on the command line is
  refused, so it never lands in shell history.
- `internal/config`: a per-user settings folder (`%AppData%\featherlight`,
  `~/Library/Application Support/featherlight`, `~/.config/featherlight`, or
  `FEATHERLIGHT_HOME`), `config.json` for settings, and the key in a separate
  `api-key` file (mode 0600 in a 0700 folder; loosened permissions are
  tightened on load). `ANTHROPIC_API_KEY` overrides the saved key. Files are
  written atomically. The `Key` type prints only a masked form.
- docs/CONFIG.md.
- `featherlight models`: lists the models your key can use (newest first,
  with a speed/cost label and the default marked), `models use <choice>`
  (a list number, a name like "sonnet", or a full ID), `models pick` (a
  numbered menu) and `models reset`. The default is the newest Haiku: the
  fastest, lowest-cost model.
- The model list (`GET /v1/models`, free) is cached in `models.json` for 7
  days. Offline, Featherlight falls back to the saved list or a short built-in
  one, and says so. A wrong clock is treated as an out-of-date cache.
- `featherlight setup` now checks the key with Anthropic before saving it:
  a rejected key is not saved and the wizard asks again; if Anthropic can't be
  reached the key is saved unchecked. After a check it offers the model list
  (Enter keeps the default). `--key-stdin` stays offline for scripts.
- docs/MODELS.md.

### Changed

- Legacy macOS builds now cover macOS 10.13–12, because Go 1.27 needs
  macOS 13.
- The quality gate now compiles every package for every target, not just
  the binary.
- 32-bit x86 builds use `GO386=softfloat` (CPUs without SSE2) and 32-bit ARM
  builds use `GOARM=6` (Raspberry Pi Zero/1).

[Unreleased]: https://github.com/jaysmith202087/featherlight/compare/v0.2.0-beta...HEAD
[0.2.0-beta]: https://github.com/jaysmith202087/featherlight/releases/tag/v0.2.0-beta
[0.1.0-alpha]: https://github.com/jaysmith202087/featherlight/releases/tag/v0.1.0-alpha
