# Known issues

Problems found during the daily builds that are not fixed yet. Newest first.
Remove an entry (or move it to a "Resolved" note in PROGRESS.md) once fixed.

## Open

- **2027-01-01 — The page's layout not yet seen in old browsers.** Checked in
  current Chromium at 1024, 800 and 360 pixels wide, and with the newer CSS
  (`@media`, `box-sizing`) taken out. On Day 39/40 look at it in IE 8/11 and an
  old Firefox on a 1024x600 screen: nothing scrolls sideways, a long web address
  wraps, the buttons under the chat share a line, and `http://localhost:8899`
  looks the same as `127.0.0.1` in IE (the `X-UA-Compatible` header). In IE 8
  the message box may stick out a few pixels if `box-sizing` is ignored.

- **2026-12-31 — The web chat page not yet tried in old browsers.** Tested with
  current Chromium on Linux with JavaScript off. On Day 39/40 check in IE 8/11
  and an old Firefox: the page reloads itself during a long reply (Chromium
  ignored a refresh to the same `#latest` address, so each one has a new `?n=`),
  it opens at the newest question, accents and emoji arrive intact, and Back
  then Send shows "Your message wasn't sent" with the text kept.

- **2026-12-30 — `featherlight serve`: two security points for the Day 30
  review.** (1) The link given to the browser contains the access code, so
  other users logged in to the same computer can read it from the process list
  for a moment. A single-use code for that link would fix it, but antivirus
  programs that fetch links first could use it up; Jupyter's way (a private
  file that redirects) is the other option. (2) Cookies are shared between
  ports of 127.0.0.1, so another local web server opened in the same browser
  receives the session cookie. Both are described in docs/WEB.md.

- **2026-12-30 — `featherlight serve` not yet tried on real Windows, macOS or
  old browsers.** Tested with current Chromium on Linux only. On Day 39/40
  check: the browser opens by itself (Windows 7 with `rundll32`, macOS with
  `open`), Ctrl-C and the Stop button, no firewall question appears, and the
  link, code form and Stop button work in IE 8/11 and an old Firefox.

- **2026-12-28 — `/paste` and `/attach` not yet tried on real Windows, and
  the attached-file wrapper not yet tried on the live API.** On Day 39/40
  check on Windows 7 and 10: `/paste`, paste 20+ lines (with tabs, blank
  lines and accents), `/end`; `/attach` with a dragged file (quoted path) and
  a Notepad "ANSI" file; a real macOS Terminal and the Linux text console:
  a multi-line paste shows line breaks as a paragraph mark. With a key, ask
  about an attached file and check Claude names and quotes it correctly.

- **2026-12-27 — Retries not yet tried on a real flaky link.** Day 15's
  retries are tested against a local server and in a network namespace with
  no network. On Day 40 (real hardware) also check: turn Wi-Fi off, send a
  message, turn it on during the waits (the reply should come); close the lid
  mid-chat, reopen and send a message (should not hang for 90 s); on Windows,
  the offline message with the network cable out (it is matched by Windows'
  English error text; other languages may get the generic "Couldn't reach the
  API" message instead).

- **2026-12-26 — Prompt caching not yet checked against the live API.**
  Day 14's caching (a `cache_control: {"type":"ephemeral"}` breakpoint on
  the newest message of each chat request) follows the documented request
  shape and is tested against hand-written fixtures (`stream_cached.sse`,
  `error_400_cache.json`); the build has no key. At the first keyed check
  (Day 40 at the latest): in a chat with a long first message (over ~4,000
  tokens), send a second message within 5 minutes and check the cost line
  shows "from cache" and `/context` shows savings; also check the token
  estimate after calibration is within ~20% of the reported prompt size.

- **2026-12-22 — Windows console code is untested on real Windows.** Day 10's
  Windows paths (ANSI enable/restore, raster-font and code-page detection,
  window width, ANSI-code-page decoding) compile and pass `go vet` for
  windows/386 and windows/amd64 on both toolchains, but the build workspace
  can't run Windows. Check them in the Day 39 VM matrix (Windows 7 SP1 with
  raster font and with Lucida Console; Windows 10 conhost; Windows Terminal):
  `featherlight setup --show` (Colors line), a reply containing `— “” … ✅ 👋`,
  and wrapping after resizing the window. Day 11 added `/clear` in chat
  (`term.Clear`, FillConsoleOutputCharacterW + SetConsoleCursorPosition):
  check it clears the window and leaves the prompt at the top.
  Day 12: open a `/export` file in Windows 7 Notepad and check the line
  breaks show (CRLF) and accented letters/emoji read correctly (UTF-8, no BOM).

- **2026-12-19 — Build can't push tags or create GitHub releases.** On
  Day 7 `git push origin v0.1.0-alpha` was refused (HTTP 403) and the GitHub
  API refused both creating a release and creating the tag ref. Pushing
  branches to `main` works. The v0.1.0-alpha tag and pre-release need Jared:
  see docs/releases/v0.1.0-alpha.md. Tried again on Day 17 (2026-12-29):
  pushing v0.2.0-beta was refused the same way, so it also waits on Jared:
  docs/releases/v0.2.0-beta.md (it replaces the alpha, which can be
  skipped). The same will apply to v0.3.0-beta (Day 32), v0.9.0-rc1 (Day 44) and v1.0 (Day 60)
  unless the session's GitHub permissions change; each release day should
  prepare a docs/releases/<tag>.md like this one.

- **2026-12-11 — Build workspace can't reach proxy.golang.org.** The cloud
  workspace that runs the daily build blocks the Go module proxy, so
  `go install golang.org/dl/go1.20.14@latest` fails there. Workaround used:
  Go 1.20.14 was built from the `go1.20.14` source tag (cloned from GitHub)
  with the installed Go as bootstrap. Each fresh run must repeat this:
  `sh scripts/setup-go.sh legacy` and `sh scripts/setup-go.sh modern` automate
  it (since Day 2 the pinned modern Go, 1.27.5, is also built from source,
  about 4 minutes, because the workspace ships Go 1.24.7). Run the gate with
  `GO=go1.27.5 STRICT_TOOLCHAINS=1` so it matches CI. Third-party
  modules can't be fetched in the workspace either — another reason to stay on
  the standard library.
