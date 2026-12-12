# Contributing to Featherlight

Thanks for helping. Featherlight exists so people with old laptops can use
Claude, so every change is judged by one question: *does it still work well on
a 2012 laptop?*

## Ground rules

- **Go standard library first.** New dependencies need a strong reason. There
  is no Anthropic SDK on purpose: the API client is plain `net/http`.
- **Must build with Go 1.20.** Legacy builds for Windows 7/8 and macOS
  10.13–10.14 use Go 1.20, so don't use newer language features or library
  functions (for example the `min`/`max` builtins, `slices`, `maps`,
  `log/slog`, `cmp`, or range-over-int). The gate below catches this.
- **Tests never call the live API.** Use recorded fixtures under `testdata/`.
- **Never log or commit an API key.** Not in tests, fixtures, error messages,
  or debug output.
- **The web server binds to 127.0.0.1 by default.** Anything that listens on
  other interfaces must be opt-in.
- **The web page stays tiny.** Server-rendered HTML that works with JavaScript
  off; optional JavaScript is ES5 only (no `let`/`const`, arrow functions,
  `fetch`, or modules) with no build step.

## Setting up

1. Install current Go from <https://go.dev/dl/>.
2. Install the pinned toolchains next to it (Go 1.20 for legacy builds and
   the pinned modern Go; versions are in `toolchains.env`):

   ```sh
   make toolchains     # runs scripts/setup-go.sh legacy and modern
   ```

   See [docs/BUILDING.md](docs/BUILDING.md) for why there are two.

3. Clone and check everything:

   ```sh
   git clone https://github.com/jaysmith202087/featherlight
   cd featherlight
   make gate
   ```

## Making a change

1. Open an issue first for anything bigger than a small fix, so we can agree on
   the approach.
2. Work on a branch. Keep commits focused, with messages that say *why*.
3. Add or update tests. `go test ./...` must pass on both toolchains.
4. Run `make gate` (gofmt, vet, tests on Go 1.20 and current Go, and
   cross-builds for every target). CI runs the same checks.
5. Open a pull request describing what changed and how you tested it. If you
   tried it on real old hardware, say which machine — that is very useful.

## Code layout

```
cmd/featherlight/   the main program (thin; calls internal/cli)
internal/cli/       command-line parsing and sub-commands
internal/version/   build and version information
scripts/            build and quality-gate scripts
```

More packages arrive as the roadmap progresses (API client, streaming,
config, chat, web server).

## Code of conduct

By taking part you agree to follow the [code of conduct](CODE_OF_CONDUCT.md).
