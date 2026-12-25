# Progress

One line per roadmap day (see [PLAN.md](PLAN.md)). The daily build works on the
first unchecked day. Days are tracked by number, not calendar date.


## Phase 1 — Foundations

- [x] Day 1 — Set up the repo: Go module, MIT license, README stub, CONTRIBUTING, code of conduct,…
  - 2026-12-11: Go module (`go 1.20` directive), `featherlight help`/`version` with tests, Makefile (build/test/cross/cross-legacy/gate), `scripts/gate.sh`, CI (gofmt, vet, race tests, build on stable Go), README, CONTRIBUTING, CODE_OF_CONDUCT, SECURITY, CHANGELOG, PLAN/PROGRESS/KNOWN_ISSUES.
  - Decisions: layout `cmd/featherlight` + `internal/*`; no-args shows help until chat lands on Day 8; short original code of conduct inspired by Contributor Covenant 2.1. Go 1.20.14 built from source here because proxy.golang.org is blocked in the build workspace.
  - Follow-up for Day 2: add the Go 1.20 job and the cross-build matrix to CI.
- [x] Day 2 — Pin two toolchains: a legacy build on Go 1.20 for Windows 7/8 and macOS 10.13–10.14,…
  - 2026-12-12: Pins in `toolchains.env` (legacy Go 1.20.14, modern Go 1.27.5); `scripts/setup-go.sh legacy|modern` + `make toolchains`; Makefile/gate read the pins, set `GOTOOLCHAIN=local`, and the gate checks versions (`STRICT_TOOLCHAINS=1` in CI). CI now has pins → modern + legacy jobs (gate, release binaries uploaded as artifacts) + non-blocking newest-stable canary. New `internal/toolchain` (target matrix, version parsing) with a test that fails if go.mod, Makefile, gate or CI drift from it; `featherlight version` shows who the build is for and warns on legacy builds. docs/BUILDING.md.
  - Decisions: Go 1.27 requires macOS 13, so legacy darwin builds cover macOS 10.13–12 and a legacy darwin/arm64 build was added (M1 Macs on 11–12); `GO386=softfloat` on 32-bit x86 (no-SSE2 CPUs) and `GOARM=6` on ARM (Pi Zero/1); Linux stays modern-only.
  - CI on GitHub confirmed green for all four jobs (pins, modern, legacy, canary). Follow-up: bump the modern pin on new Go point releases.
- [x] Day 3 — Write a minimal Messages API client with plain `net/http` (no SDK), and map API errors…
  - 2026-12-13: New `internal/api`: Messages API client on plain `net/http` (`CreateMessage`, request types, `Text()`, `StopNote()`), request validation before sending, 8 MB reply cap, key masked in `String/GoString` and scrubbed from transport errors. Typed errors (`APIError`, `NetworkError`, `DecodeError`, `ValidationError`, `ErrNoAPIKey`), `api.Explain` (plain English for every API error type plus certificate/clock, DNS, timeout, refused/reset incl. Windows wording) and `api.IsRetryable` for Day 15. 20 tests against fixtures in `internal/api/testdata` via `httptest` (incl. a real untrusted-TLS case); docs/API_CLIENT.md.
  - Decisions: content always sent as text blocks (ready for attachments later); `anthropic-version: 2023-06-01`; fixtures are hand-written from the documented response/error shapes because the build has no key — swap in live captures at the first keyed release check. The gate now runs `go build ./...` per target so not-yet-wired packages are cross-compiled too.
  - Follow-up: Day 4 adds `stream: true` on the same `post` path; the client isn't wired into a command until `ask` (Day 7) / chat (Day 8).
- [x] Day 4 — Add streaming: a server-sent-events parser for streamed replies, tested against…
  - 2026-12-14: Streaming in `internal/api`: a standards-following SSE parser (`sse.go`: LF/CRLF/CR, comments, multi-line data, BOM, 1 MB line / 4 MB event caps) and `CreateMessageStream` (`Next`/`Event`/`Err`/`Message`/`Close`) plus `StreamMessage(ctx, req, onText)`. Handles every documented event type, keeps the partial reply on any failure, maps mid-stream `error` events to `*APIError{InStream: true}` and early EOF to a retryable "connection dropped" error; a 200 that isn't an event stream (captive portal) is a `DecodeError`. 6 recorded streams in `testdata/*.sse`, 40+ new tests (whole, 1-byte and 7-byte chunks, CRLF/CR/BOM variants, idle timeout, pings, cancel); docs/API_CLIENT.md has a Streaming section.
  - Decisions: streams ignore the HTTP client's total timeout and use a 90 s idle timeout instead (`Client.StreamIdleTimeout`; pings keep slow replies alive); no automatic reconnect (a reply can't be resumed — retries are Day 15); thinking text goes to `ContentBlock.Thinking`, never `Text()`; pings and unknown/future event types are skipped. Fixtures are hand-written from the documented stream format (no key in the build) — replace with live captures at the first keyed check.
  - Follow-up: Day 9 prints `StreamMessage` output to the terminal and wires Ctrl-C to context cancel.
- [x] Day 5 — Add config and key storage: per-OS config folder, a `featherlight setup` wizard, key…
  - 2026-12-15: `featherlight setup` wizard (hidden key entry, up to 3 tries, keep/replace prompt, warning for keys without `sk-ant-`), plus `--show` (folder, masked key and its source, settings), `--key-stdin` (scripts) and `--forget-key`. New `internal/config`: per-OS folder (`%AppData%`, `~/Library/Application Support`, XDG/`~/.config`, `FEATHERLIGHT_HOME` override), `config.json` (version, model, max_tokens=1024) and a separate `api-key` file written atomically with 0600 in a 0700 folder; loose permissions are tightened on load; `ANTHROPIC_API_KEY` overrides the file. `Key` type prints only the masked form (fmt and JSON). New `internal/term`: echo off via ioctl (Linux/macOS) and SetConsoleMode (Windows 7+), restored on Ctrl-C; tested on a real pty. docs/CONFIG.md. ~45 new tests, incl. no-leak checks on every setup output.
  - Decisions: key kept out of config.json so settings can go in bug reports; Windows relies on %AppData%'s per-user ACL instead of setting ACLs; a key passed as a command-line argument is refused (shell history) and never echoed; a damaged config.json is moved to `config.json.broken` by setup; pasted quotes/`export`/`ANTHROPIC_API_KEY=` prefixes are stripped. No live key check yet (no models call until Day 6).
  - Follow-up: Day 6 can verify the key with the free models-list call during setup and store the chosen model in `config.Model`; Day 7 `ask` uses `store.ResolveKey()`.
- [x] Day 6 — Add a model picker: fetch the model list from the API, cache it, default to a fast…
  - 2026-12-18: `featherlight models` (list newest first with speed/cost labels, `*` = in use, default marked), `models use <number|name|family|ID>`, `models pick` (numbered menu), `models reset`, `--refresh`. New `api.Client.ListModels` (GET /v1/models, paged via `after_id`, 10-page cap) and `internal/models` (tiers, default = newest Haiku → newest Sonnet → newest, fuzzy matching with ambiguity errors, `models.json` cache with 7-day TTL, wrong-clock guard, `Get` always returns a usable list: fresh cache → API → stale cache → built-in). Setup now checks the key with the free models call before saving (401 → not saved, ask again; offline/overloaded → saved unchecked) and then offers the model list. `setup --show` names the resolved default. docs/MODELS.md; ~40 new tests.
  - Decisions: built-in offline fallback uses the 4.5 aliases (`claude-haiku-4-5` default) because they are documented and verifiable; the real default follows whatever Haiku the API lists. `--key-stdin` stays offline (scripts). CLI tests get a local fake API via `Env.NewClient` plus a TestMain transport that refuses non-local hosts, so no test can ever reach the real API. Model fixtures are hand-written from the documented shape — swap in a live capture at the first keyed check.
  - Follow-up: Day 7 `ask` uses `models.Resolve(cfg.Model, cat)`; on a 404 model error, suggest `featherlight models --refresh`.
- [x] Day 7 — Review week 1: cross-compile every target, fix issues, tag v0.1.0-alpha (`featherlight…
  - 2026-12-19: New `featherlight ask` (one-shot question, reply streamed to stdout): `--model` (list number/name/full ID; full IDs skip the catalog), `--max-tokens`, `--system`, `--no-stream`, `--usage`; flags before or after the words, `--` for questions starting with "-"; `-` appends piped text (UTF-8, 1 MB cap), no words + pipe = question. Ctrl-C keeps the partial reply (exit 130); stop reasons, mid-stream errors and 404 models explained. Fake API now serves `/v1/messages` from the recorded fixtures; 30+ new tests incl. a simulated Ctrl-C (`Env.Ctx`). Review: help gets a "Getting started" block, README status/quick start, docs/ASK.md, CHANGELOG `[0.1.0-alpha]`. Full gate green on Go 1.20.14 and 1.27.5, all 8 modern + 4 legacy targets; race tests green. Release binaries built (5.2–7.2 MB each).
  - Blocked: this session may not push tags or create releases (git tag push and the releases/refs API both returned 403), so the v0.1.0-alpha tag and pre-release are waiting on Jared — steps and release notes in docs/releases/v0.1.0-alpha.md (KNOWN_ISSUES.md).
  - Decisions: alpha to be published as a GitHub *pre-release*; `ask` validates the question before touching the key so usage errors never go online; with a saved model `ask` makes exactly one request; no automatic retry yet (Day 15). Still no live-API check — the build has no key.
  - Follow-up: Day 8 chat reuses `sendAsk`'s printing/stop logic; a keyed smoke test of `ask` on real hardware (Day 40) should replace the hand-written fixtures.

## Phase 2 — Terminal chat

- [x] Day 8 — Interactive chat with multi-turn history and basic line editing.
  - 2026-12-20: `featherlight` (no args) and `featherlight chat` start a chat: full history sent each turn, `--model`/`--max-tokens`/`--system`, `/help` and `/quit` (`/exit`, `/bye`, `/q`); only one-word `/x` lines are commands, so "/etc/hosts …" is a message. Failed or cut-off replies drop that exchange (history stays valid) and Up brings the message back; length-limited replies are kept with a note; empty replies are dropped. Piped input = one message per line, replies only. New `internal/lineedit` (arrows, Home/End, word moves/deletes, Ctrl-A/E/B/F/U/K/W/T/L, Up/Down history with edits kept while browsing, wide/combining-character cursor maths, sideways scroll for long lines, no per-key redraw during pastes, 32K-character cap) and `term.MakeRaw`/`term.Width`. `ask` and `chat` now share `openSession`. ~90 new tests incl. a chat on a real pty (raw mode on for typing, off for the reply, terminal restored). docs/CHAT.md, README, CHANGELOG.
  - Decisions: Windows keeps the console's own cooked line input (Win7 has no escape-sequence input; its console already has arrow editing, Up/Down and F7 history, and Go reads it as UTF-8) — Day 10 can revisit. Replies stream (reusing the Day 4 code) but Ctrl-C during a reply still ends the program — that's Day 9. Ctrl-C clears a typed line, on an empty line it leaves. History is per session, in memory.
  - Follow-up: Day 9 — Ctrl-C stops a reply and keeps the chat; Day 11 adds the rest of the slash commands to `chat.command`; Day 16 bracketed/multi-line paste (today each pasted line is its own message).
- [x] Day 9 — Stream replies to the terminal; Ctrl-C stops a reply without quitting.
  - 2026-12-21: In chat, Ctrl-C during a reply cancels just that request (signal caught only while a reply streams; at the prompt Ctrl-C keeps its Day 8 meaning) and the prompt comes back. New `replyWriter` (`internal/cli/reply.go`) used by chat and `ask`: on a terminal it word-wraps to the window width (one column short, for consoles that auto-wrap), hanging indents for list items/indented lines, never wraps inside ``` code blocks, breaks over-long words (URLs, CJK) at the edge, strips C0/C1 control characters and ESC (no terminal-escape injection from a reply), and shows `...` until the first text (erased with backspaces, which work on the Win7 console). Pipes/files get the exact bytes as before. ~20 new tests: wrapping property test (chunking-independent, words unchanged, widths respected), fake-signal chat tests, and a real SIGINT sent to the process during a reply on a pty. docs/CHAT.md, docs/ASK.md, README, CHANGELOG.
  - Decisions: a stopped reply's visible part is kept in the history (like claude.ai) so Claude knows what it said; stopped before any text → message dropped, Up brings it back. No forced quit on a second Ctrl-C (Go's context cancel ends the request at once). Words are held until the next space so a word is never split by wrapping (at most a one-word delay).
  - Follow-up: Day 10 — Windows has no width yet (`term.Width` returns 0 there, so the console wraps); add GetConsoleScreenBufferInfo. Unix terminals echo `^C` during a reply (cosmetic). Day 11 `/new` lets people drop a kept partial reply.
- [x] Day 10 — Windows console support: UTF-8, color only where the console supports it, plain…
  - 2026-12-22: Colors in chat (`You:` bold green, `Claude:` bold magenta, errors red) only where supported: Unix terminals (not `TERM=dumb`/unset), Windows 10+ via `term.EnableANSI` (ENABLE_VIRTUAL_TERMINAL_PROCESSING, restored on exit), ANSICON/ConEmu; plain on the Win7/8 console, pipes and files. `FEATHERLIGHT_COLOR=auto|always|never`, `NO_COLOR`, `color` in config.json; `setup --show` prints a `Colors:` line. New `term.CanShow`: on the classic Windows console, no astral-plane characters, and with a raster font only the output code page (checked with WideCharToMultiByte, no best fit); replies then show look-alikes (`--`, `"`, `...`, base letters for Latin-1/Extended-A, emoji dropped, else `?`). `term.Width` on Windows (GetConsoleScreenBufferInfo, visible window). New `internal/textin`: piped text in UTF-16 (BOM, streamed for chat) or the legacy code page (Windows ANSI CP via MultiByteToWideChar; Windows-1252 elsewhere) becomes UTF-8 with a one-time note; NUL = binary, refused. Line editor measures colored prompts correctly. ~25 new tests incl. an AST test that all printed message literals are ASCII. docs/TERMINAL.md.
  - Decisions: no `chcp 65001`/SetConsoleOutputCP (Go already writes UTF-16 to the console; changing the code page breaks other programs on Win7); "plain fallback on Windows 7" = no colors rather than SetConsoleTextAttribute; masked keys now use `...` instead of `…` (ASCII everywhere in our own output); look-alikes only on terminals, never in history or pipes.
  - Follow-up: Windows code paths are cross-compiled and vetted but not yet run on real Windows (Day 39/40 VM/hardware check, see KNOWN_ISSUES.md). Day 11 slash commands can use `console.paint` for headings.
- [x] Day 11 — Slash commands: `/new` `/model` `/save` `/load` `/clear` `/cost` `/help` `/quit`.
  - 2026-12-23: New `internal/cli/slash.go` command table with aliases (`/reset`, `/open`, `/cls`, `/usage`, `/exit`...), arguments (`/save Trip plans`, `/model sonnet`, `/load 2`), "Did you mean" for typos and `//` to send text starting with `/`. `/new` starts over (keeps model and `--system`); `/model` lists or switches for this chat only; `/save`/`/load` use the new `internal/chats` package (versioned JSON in `<settings>/chats`, strict alternation checks, atomic 0600 writes, Windows-safe names, case-insensitive lookup, paths like `~/usb/x.json`); `/load` lists newest first, restores model and instructions, and shows the last exchange (sanitized). `/clear` = clear screen (`term.Clear`: ANSI on Unix, console API on Windows 7+). `/cost` = tokens sent/written since start and last reply. `setup --show` prints the chats folder. ~25 new tests; docs/CHAT.md, new docs/CHATS.md.
  - Decisions: `/clear` clears only the screen (`/new` forgets), so the two don't overlap; `/new`/`/load` with unsaved changes and `/save` over another chat ask by "type it again" (never in piped mode); `/model` doesn't change the saved default; `/cost` shows tokens only (money estimate + price table are Day 13). Saving now is a light start on Day 12, which adds Markdown export, a `featherlight chats` list and `--resume`.
  - Follow-up: Day 12 builds on `internal/chats` (format v1). Windows `term.Clear` untested on real Windows (added to KNOWN_ISSUES).
- [x] Day 12 — Save conversations as JSON with Markdown export; list and resume past chats.
  - 2026-12-24: New `featherlight chats` command: list (newest first, size column, `--all` past 20), `show <chat>` (Markdown to stdout), `export <chat> [file]` (`.md` next to the chat or at a path, never over a `.json`), `open <chat>`/`continue`. `featherlight chat --resume <number|name|path>` and `--continue` (newest) open a saved chat at start-up; `--model`/`--system` beat the saved ones. `/export [name|path]` (alias `/md`) in chat, `/resume` alias of `/load`. New `chats.Markdown`: title, model/dates line, instructions as a quote, `## You`/`## Claude` per message; strips control characters and closes code fences a stopped reply left open. Autosave (`featherlight setup --autosave on|off`, `"autosave"` in config.json, shown by `setup --show`): saves after every reply incl. stopped ones; `/save <name>` renames the autosaved file; a failure is reported once and the chat goes on. ~25 new tests (Markdown golden/CRLF/fences/escapes, chats list/show/export, resume/continue, autosave incl. failure). docs/CHAT.md (new "Saved chats" table), docs/CHATS.md (export + autosave), README, CHANGELOG.
  - Decisions: autosave is **off by default** (keeps the Day 8 promise that nothing lands on disk unless asked; one command turns it on). Exports made on Windows use CRLF because Notepad before Win10 1809 shows LF-only files as one line; no BOM (it confuses other tools). `chats show` prints LF everywhere (it's for consoles/pipes). Listing doesn't open files (fast on slow disks), so it shows file name/date/size, not titles. Deleting/renaming saved chats is left to Day 22 (sidebar, trash folder).
  - Follow-up: Day 13 cost meter can reuse `chatFile()`; Day 22 should share `resolveChat`/`chats.List` with the web sidebar; Markdown CRLF/Notepad view to check in the Day 39 Windows 7 VM pass.
- [x] Day 13 — Cost meter: token usage per reply, session totals, a user-editable price table, and a…
  - 2026-12-25: New `internal/cost`: built-in price table (all current models incl. Fable/Mythos/Opus/Sonnet 5.x, Haiku 5.5 long-prompt tier, cache write/read prices, copied from Anthropic's pricing page today), longest-prefix model matching, user-editable `prices.json` laid over the built-ins (line-numbered errors, falls back to built-ins), money formatting, and a per-month `spending.json` ledger (totals only, 12 months). Chat shows a dim `(N in, M out, about $X)` line after each reply; `/cost` shows session/last-reply cost, model prices and month total; `ask --usage` adds the estimate. New `featherlight cost` command (`--prices`, `--edit-prices`, `--cap`, `--line`, `--reset`); `setup --show` shows cap and cost line. ~25 new tests (fixture `stream_unpriced.sse`), docs/COST.md.
  - Decisions: the cap is a warning, not a lock (estimates can't see other spending on the key; the Console limit is the real one) — warns at 80% and 100% once per session; once reached, an interactive chat holds the next message until it's sent again (Up+Enter), `ask`/piped chats warn and continue. Cap and cost-line settings live under `featherlight cost` rather than `setup` (setup already has four modes). Cache writes priced at the 5-minute rate. Replies stopped with Ctrl-C still count (tokens were used).
  - Follow-up: Day 14 prompt caching should check `cache_creation` 5m/1h split if it ever uses the 1-hour cache. `models.FallbackDefault` is still `claude-haiku-4-5` while Haiku 5.5 is 10x cheaper — consider switching the offline fallback. Day 26 settings page reuses `parseCap`/`config.SpendingCap`.
- [ ] Day 14 — Context management: trim old turns at a token budget; use prompt caching to cut cost.
- [ ] Day 15 — Flaky-network handling: timeouts, retry with backoff on rate-limit and overload…
- [ ] Day 16 — Attach text files (`/attach`) with a size limit; multi-line paste mode.
- [ ] Day 17 — Review, write terminal user docs, tag v0.2.0-beta.

## Phase 3 — Light web page

- [ ] Day 18 — Local web server bound to 127.0.0.1 only, with a per-session token and CSRF…
- [ ] Day 19 — Server-rendered chat page that works with plain form posts and no JavaScript.
- [ ] Day 20 — CSS for small screens (1024×600 and up), no web fonts, whole page under 30 KB.
- [ ] Day 21 — Optional ES5 JavaScript (no build step) that streams replies, with a polling fallback…
- [ ] Day 22 — Conversation sidebar: list, rename, search, delete (to a trash folder).
- [ ] Day 23 — Server-side Markdown rendering with HTML sanitizing; code blocks with copy buttons.
- [ ] Day 24 — Light, dark and high-contrast themes.
- [ ] Day 25 — Image attach: the server shrinks images before sending, to save bandwidth and cost.
- [ ] Day 26 — Settings page: masked key, model, max reply length, spending cap, theme.
- [ ] Day 27 — Accessibility: keyboard-only use, screen-reader labels, large-text mode.
- [ ] Day 28 — Low-bandwidth mode: gzip, shorter default replies, no-streaming option.
- [ ] Day 29 — Optional "use from my phone on the same Wi-Fi" mode, off by default and PIN-protected.
- [ ] Day 30 — Security review: threat model, key handling, XSS tests, `govulncheck` dependency audit.
- [ ] Day 31 — Performance pass on a throttled VM (1 CPU, 1 GB RAM); record RAM and CPU numbers.
- [ ] Day 32 — Review, tag v0.3.0-beta.

## Phase 4 — Packaging and old-OS testing

- [ ] Day 33 — Release builds for Windows (32/64-bit), macOS (Intel legacy, Intel modern, Apple…
- [ ] Day 34 — Windows package: zip with a double-click start file, icon and version info,…
- [ ] Day 35 — macOS package: app wrapper plus command-line tarball, Gatekeeper instructions.
- [ ] Day 36 — Linux packages: tarball, .deb, and an install script that verifies checksums.
- [ ] Day 37 — Certificate fallback: old Windows 7 machines often have outdated root certificates, so…
- [ ] Day 38 — Wrong-clock detection: a dead CMOS battery breaks secure connections; show a clear…
- [ ] Day 39 — Virtual-machine test matrix (Windows 7 SP1, Debian i386, Ubuntu 18.04, macOS 10.13…
- [ ] Day 40 — (Jared) Real-hardware test day on your MSI and any old laptop you can borrow, from a…
- [ ] Day 41 — Update check: notify-only, verifies checksums, can be turned off.
- [ ] Day 42 — Translation scaffold, English and Spanish first.
- [ ] Day 43 — Fix bugs found in testing.
- [ ] Day 44 — Tag v0.9.0-rc1 and publish a GitHub pre-release.

## Phase 5 — Docs and community

- [ ] Day 45 — README rewrite: screenshots, three-step quick start, "which download do I need?" table.
- [ ] Day 46 — Lightweight docs site on GitHub Pages: per-OS install guides, getting an API key,…
- [ ] Day 47 — FAQ and troubleshooting: certificate errors, clock, antivirus false alarms, 32-bit…
- [ ] Day 48 — Contributor setup: issue templates, good-first-issue list, ROADMAP.md.
- [ ] Day 49 — Privacy statement: no telemetry, chats stay on disk, exactly what is sent to Anthropic.
- [ ] Day 50 — Recorded terminal demo GIF and a short screen-capture video.
- [ ] Day 51 — (Jared) Private beta: invite 5–10 people with old laptops; collect feedback in GitHub…
- [ ] Day 52 — Fix beta feedback.

## Phase 6 — Launch

- [ ] Day 53 — Final security and license audit, third-party licenses file.
- [ ] Day 54 — Release candidate 2 and a full test-matrix rerun.
- [ ] Day 55 — Draft launch posts (Show HN, r/opensource, r/linux, r/selfhosted, dev.to, Product…
- [ ] Day 56 — Draft a launch Short and Facebook post for Jared's channels.
- [ ] Day 57 — Buffer day for slipped work.
- [ ] Day 58 — Buffer day for slipped work.
- [ ] Day 59 — Build v1.0.0: checksums, release notes, docs freeze.
- [ ] Day 60 — (Jared) Launch day: publish the release and the posts. Claude writes a retrospective…
