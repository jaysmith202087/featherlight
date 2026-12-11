# Featherlight — 60-Day Build Plan

Copied from the plan doc "Featherlight — 60-Day Build Plan" (dated 2026-12-10).
This file is the roadmap the daily build follows. Progress lives in
[PROGRESS.md](PROGRESS.md); problems live in [KNOWN_ISSUES.md](KNOWN_ISSUES.md).

## What Featherlight is

Featherlight is a free, open-source app that lets people chat with Claude on
laptops too old for claude.ai. Version 1.0 ships on Feb 8, 2027, which is Day 60
of a build that starts Dec 11, 2026.

The problem: claude.ai and the Claude desktop app need a modern browser or OS. A
2012 laptop running Windows 7, an old MacBook stuck on macOS 10.13, or a 2 GB
Linux netbook can't run them well. Featherlight is one small program, under
15 MB, that uses around 30 MB of RAM. It does the heavy lifting (secure
connection, streaming, history) itself, so the old machine only shows text.

**Who it's for:** students, families and nonprofits with hand-me-down laptops,
people in places where new hardware is expensive, and anyone reviving an old
machine.

**How people use it:** two ways, from the same program.

- **Terminal chat:** run `featherlight` and type. This works even in the
  Windows 7 command prompt.
- **Light web page:** run `featherlight serve` and open `http://127.0.0.1:8899`
  in any browser on the laptop, even an outdated Firefox or Chrome. The page
  works without JavaScript, and streams replies when JavaScript is available.

### Decisions and assumptions

| Decision | Choice | Why |
| --- | --- | --- |
| How it connects to Claude | The user's own Anthropic API key | The officially supported way for third-party apps; pay per use, no subscription needed. Claude.ai logins are not reused. |
| Target machines | Windows 7 SP1 and newer, macOS 10.13 High Sierra and newer, Linux 32- and 64-bit (incl. old Chromebooks with Linux) | Covers the hand-me-down laptops people actually have. |
| Language | Go, one static binary, no installer or runtime | Nothing to install; cross-compiles to every target from one machine. |
| License | MIT | Simple and permissive, so others can fork and package it. |
| Where the code lives | Public GitHub repo `jaysmith202087/featherlight` | Open source from Day 1. |
| Name | Featherlight (working name) | Says "light"; avoids putting Anthropic's "Claude" trademark in the product name. Easy to change before launch. |

## Architecture

Featherlight is one Go program that holds the whole app. The old laptop's
browser or terminal only displays text, so its age stops mattering.

```
 old browser ──plain HTTP on 127.0.0.1──┐
                                         ├──> featherlight (Go) ──HTTPS──> Anthropic Messages API
 terminal ───────stdin/stdout───────────┘        │
                                                 └── chats on disk (JSON + Markdown)
```

The browser talks to Featherlight over plain local HTTP, so it never needs
modern encryption. Featherlight makes the secure connection to Anthropic itself.

| Choice | Why |
| --- | --- |
| Go, single static binary | No installer and no runtime. Cross-compiles to Windows, macOS and Linux, including 32-bit, from one machine. |
| Two builds per OS | [Go 1.21 requires Windows 10 and macOS 10.15](https://go.dev/doc/go1.21#ports), so legacy builds use Go 1.20, the last release that runs on Windows 7 and macOS 10.13. |
| No Anthropic SDK, plain HTTP | Fewer dependencies, smaller file, works on the older toolchain. |
| Server-rendered HTML, ES5 JavaScript as an extra | Works in browsers years out of date, and even with JavaScript off. |
| Chats stored as JSON + Markdown files | Easy to back up, read and move; no database. |
| Bound to 127.0.0.1 with a session token | Other machines on the network can't reach it unless the user turns that on. |

## 60-day roadmap

The build runs in six phases, each ending in a tagged release: alpha on Day 7,
terminal beta on Day 17, web beta on Day 32, release candidate on Day 44, and
v1.0 on Day 60. Each day below is one daily build run. Items marked
**(Jared)** need Jared.

### Phase 1 — Foundations (Days 1–7, Dec 11–17)

1. Set up the repo: Go module, MIT license, README stub, CONTRIBUTING, code of conduct, Makefile, and GitHub Actions CI running vet and tests.
2. Pin two toolchains: a **legacy** build on Go 1.20 for Windows 7/8 and macOS 10.13–10.14, and a **modern** build on current Go. CI builds both.
3. Write a minimal Messages API client with plain `net/http` (no SDK), and map API errors to plain-English messages.
4. Add streaming: a server-sent-events parser for streamed replies, tested against recorded sample streams.
5. Add config and key storage: per-OS config folder, a `featherlight setup` wizard, key file readable only by the user, env-var override, key never logged.
6. Add a model picker: fetch the model list from the API, cache it, default to a fast low-cost model.
7. Review week 1: cross-compile every target, fix issues, tag **v0.1.0-alpha** (`featherlight ask "..."` one-shot questions).

### Phase 2 — Terminal chat (Days 8–17, Dec 18–27)

8. Interactive chat with multi-turn history and basic line editing.
9. Stream replies to the terminal; Ctrl-C stops a reply without quitting.
10. Windows console support: UTF-8, color only where the console supports it, plain fallback on Windows 7.
11. Slash commands: `/new` `/model` `/save` `/load` `/clear` `/cost` `/help` `/quit`.
12. Save conversations as JSON with Markdown export; list and resume past chats.
13. Cost meter: token usage per reply, session totals, a user-editable price table, and a spending-cap warning.
14. Context management: trim old turns at a token budget; use prompt caching to cut cost.
15. Flaky-network handling: timeouts, retry with backoff on rate-limit and overload errors, clear offline messages.
16. Attach text files (`/attach`) with a size limit; multi-line paste mode.
17. Review, write terminal user docs, tag **v0.2.0-beta**.

### Phase 3 — Light web page (Days 18–32, Dec 28–Jan 11)

18. Local web server bound to 127.0.0.1 only, with a per-session token and CSRF protection; `featherlight serve` opens the browser.
19. Server-rendered chat page that works with plain form posts and no JavaScript.
20. CSS for small screens (1024×600 and up), no web fonts, whole page under 30 KB.
21. Optional ES5 JavaScript (no build step) that streams replies, with a polling fallback for very old browsers.
22. Conversation sidebar: list, rename, search, delete (to a trash folder).
23. Server-side Markdown rendering with HTML sanitizing; code blocks with copy buttons.
24. Light, dark and high-contrast themes.
25. Image attach: the server shrinks images before sending, to save bandwidth and cost.
26. Settings page: masked key, model, max reply length, spending cap, theme.
27. Accessibility: keyboard-only use, screen-reader labels, large-text mode.
28. Low-bandwidth mode: gzip, shorter default replies, no-streaming option.
29. Optional "use from my phone on the same Wi-Fi" mode, off by default and PIN-protected.
30. Security review: threat model, key handling, XSS tests, `govulncheck` dependency audit.
31. Performance pass on a throttled VM (1 CPU, 1 GB RAM); record RAM and CPU numbers.
32. Review, tag **v0.3.0-beta**.

### Phase 4 — Packaging and old-OS testing (Days 33–44, Jan 12–23)

33. Release builds for Windows (32/64-bit), macOS (Intel legacy, Intel modern, Apple Silicon), Linux (386, amd64, arm, arm64), with checksums.
34. Windows package: zip with a double-click start file, icon and version info, SmartScreen guidance.
35. macOS package: app wrapper plus command-line tarball, Gatekeeper instructions.
36. Linux packages: tarball, .deb, and an install script that verifies checksums.
37. Certificate fallback: old Windows 7 machines often have outdated root certificates, so embed a CA bundle used only when the system store fails.
38. Wrong-clock detection: a dead CMOS battery breaks secure connections; show a clear "fix your date and time" message.
39. Virtual-machine test matrix (Windows 7 SP1, Debian i386, Ubuntu 18.04, macOS 10.13 where possible); results in TESTING.md.
40. **(Jared)** Real-hardware test day on your MSI and any old laptop you can borrow, from a checklist.
41. Update check: notify-only, verifies checksums, can be turned off.
42. Translation scaffold, English and Spanish first.
43. Fix bugs found in testing.
44. Tag **v0.9.0-rc1** and publish a GitHub pre-release.

### Phase 5 — Docs and community (Days 45–52, Jan 24–31)

45. README rewrite: screenshots, three-step quick start, "which download do I need?" table.
46. Lightweight docs site on GitHub Pages: per-OS install guides, getting an API key, costs in plain English.
47. FAQ and troubleshooting: certificate errors, clock, antivirus false alarms, 32-bit machines.
48. Contributor setup: issue templates, good-first-issue list, ROADMAP.md.
49. Privacy statement: no telemetry, chats stay on disk, exactly what is sent to Anthropic.
50. Recorded terminal demo GIF and a short screen-capture video.
51. **(Jared)** Private beta: invite 5–10 people with old laptops; collect feedback in GitHub Discussions.
52. Fix beta feedback.

### Phase 6 — Launch (Days 53–60, Feb 1–8)

53. Final security and license audit, third-party licenses file.
54. Release candidate 2 and a full test-matrix rerun.
55. Draft launch posts (Show HN, r/opensource, r/linux, r/selfhosted, dev.to, Product Hunt) for Jared to post.
56. Draft a launch Short and Facebook post for Jared's channels.
57. Buffer day for slipped work.
58. Buffer day for slipped work.
59. Build **v1.0.0**: checksums, release notes, docs freeze.
60. **(Jared)** Launch day: publish the release and the posts. Claude writes a retrospective and a post-1.0 roadmap.

## How the daily build runs

A scheduled task runs every day at 4:41 PM ET and completes exactly one roadmap
day. The plan is tracked by **day number, not date**, so a missed or failed run
doesn't skip work. The next run picks up the first unfinished day.

Each run:

1. Opens the repo and reads `PLAN.md` (this roadmap) and `PROGRESS.md` (which days are done, with notes).
2. Works on the next unfinished day on a branch, then merges to `main` only when `go vet`, tests, and the legacy and modern cross-builds pass.
3. Ticks the day off in `PROGRESS.md` with a 2–3 line note, and logs any problems in `KNOWN_ISSUES.md`.
4. Sends Jared one phone notification: what got built, and anything waiting on him.
5. Stops itself after Day 60 is done.

Testing happens at three levels: unit tests every day, a cross-build of all OS
targets every day, and old-OS runs at the phase reviews (virtual machines on
Day 39, real hardware on Day 40). The cloud workspace can't boot Windows 7
directly, so real-machine checks are where it counts.

### What Jared needs to do

- [x] Before the first run: create an empty public repo named `featherlight` on GitHub.
- [ ] Get an Anthropic API key at console.anthropic.com and add about $5 of credit, for live tests at each release. The daily runs test against recorded sample replies, so they need no key. Never paste the key into chat or the repo.
- [ ] Day 40: run the test checklist on the MSI and any old laptop available.
- [ ] Day 51: invite 5–10 beta testers.
- [ ] Day 60: publish the release and the launch posts.

## Risks and definition of done

| Risk | Effect | Plan |
| --- | --- | --- |
| Go 1.20 no longer gets security fixes | Legacy builds for Windows 7/8 and macOS 10.13–10.14 run on an unpatched toolchain | Label legacy downloads clearly; keep the legacy code path small; recommend modern builds wherever the OS allows. |
| Outdated root certificates on old Windows | Secure connection to the API fails | Embedded CA bundle fallback (Day 37). |
| Antivirus flags an unsigned Go binary | Users get scared off | Publish checksums and build from public CI; document how to report false positives; consider code signing after 1.0. |
| API cost surprises users | Bad first impression | Cost meter, spending cap, and a cheap default model (Days 6 and 13). |
| A daily run fails or slips | Plan falls behind | Day-number tracking, two buffer days (57–58), and the run notifies Jared on failure. |
| Testing without real old machines | Bugs found late | VM matrix on Day 39, real hardware on Day 40, beta testers on Day 51. |

**v1.0 is done when:** a person with a Windows 7, macOS 10.13 or 32-bit Linux
laptop can download one file, paste an API key, and chat in the terminal or the
browser page. It should use under 50 MB of RAM, show costs as they go, keep
chats on their disk, and be documented well enough that a non-programmer can
set it up in 5 minutes.

## Build rules (for every daily run)

- Go, standard library preferred, no Anthropic SDK.
- Code must compile with Go 1.20 (legacy) and current Go (modern).
- Tests never call the live API; they use recorded fixtures.
- Never commit or log an API key or other secret.
- The web server binds to 127.0.0.1 by default; the page stays tiny and ES5-only.
- Quality gate before merging to `main`: gofmt, go vet, go test on both
  toolchains, and cross-builds for windows/386, windows/amd64, darwin/amd64,
  darwin/arm64, linux/386, linux/amd64, linux/arm, linux/arm64.
