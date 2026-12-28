# Featherlight

**Chat with Claude on old laptops.** Featherlight is a free, open-source
(MIT) program that lets you talk to Claude from machines too old for
claude.ai — Windows 7 SP1, macOS 10.13 High Sierra, 32-bit Linux netbooks —
using your own Anthropic API key.

> **Status: first alpha, `v0.1.0-alpha` (Day 7 of a 60-day build).** You can
> save your key, pick a model and ask one-shot questions from the terminal.
> Interactive chat with saved conversations is in progress on `main` and ships in v0.2; the web
> page comes in v0.3; v1.0 is planned for Day 60. Expect rough edges. Follow along in [PROGRESS.md](PROGRESS.md);
> the full roadmap is in [PLAN.md](PLAN.md).

## What it will do

- **One small file.** A single program under 15 MB using around 30 MB of RAM.
  No installer, no runtime, no Electron.
- **Terminal chat.** Run `featherlight` and type — works even in the Windows 7
  command prompt.
- **Light web page.** Run `featherlight serve` and open
  `http://127.0.0.1:8899` in any browser on the laptop, even an outdated one.
  The page works without JavaScript.
- **Your key, your disk.** You use your own Anthropic API key and pay only for
  what you use. Chats are saved as plain files on your computer. No telemetry.

Featherlight does the heavy lifting — the secure connection to Anthropic,
streaming, history — so the old machine only has to show text.

## Try the alpha

Download the file for your computer from the
[v0.1.0-alpha release](https://github.com/jaysmith202087/featherlight/releases/tag/v0.1.0-alpha)
(see [Builds](#builds) for which one), or build from source. Then:

```
featherlight setup                                  # paste your API key once
featherlight ask "What can I do with an old laptop?"
featherlight ask --model sonnet "Explain this error:" - < error.txt
```

Replies stream in as they are written; Ctrl-C stops one early. Options and
piping: [docs/ASK.md](docs/ASK.md).

Building from `main`? Run `featherlight` with no arguments to chat: Claude
remembers the conversation, arrow keys edit your line, Up brings back earlier
messages, Ctrl-C stops a reply without leaving, and `/quit` leaves.
`/save` keeps a conversation and `/load` (or `featherlight chat --continue`)
picks it up later; `featherlight chats` lists saved chats, `/export` writes a
Markdown copy, and `featherlight setup --autosave on` saves every chat for
you. `/attach notes.txt` sends a text file with your next message and
`/paste` takes several lines at once. `/model` switches
model, `/new` starts over and `/cost` shows the tokens used and what they
cost. See [docs/CHAT.md](docs/CHAT.md). After each reply a short line shows
its tokens and estimated price; `featherlight cost` shows this month's
estimated spending and `featherlight cost --cap 5` sets a monthly
spending-cap warning: [docs/COST.md](docs/COST.md). Long chats stay
affordable: past a 32,000-token budget the oldest messages stop being sent,
and prompt caching makes follow-up messages much cheaper (`/context` shows
both): [docs/CONTEXT.md](docs/CONTEXT.md). On a flaky connection, or when
Claude is busy, messages are sent again automatically a few times:
[docs/NETWORK.md](docs/NETWORK.md). Colors show where the console supports them
(plain text on the Windows 7 console), and characters the console can't
draw are shown as look-alikes: [docs/TERMINAL.md](docs/TERMINAL.md).

## Your API key

Run `featherlight setup` once and paste your Anthropic API key (create one at
<https://console.anthropic.com/settings/keys>). The key is hidden while you
paste it and saved in a file only your user account can read; it is never
printed or logged. `featherlight setup --show` shows where settings live and
which key is in use (masked). Setting `ANTHROPIC_API_KEY` overrides the saved
key. Details: [docs/CONFIG.md](docs/CONFIG.md).

## Choosing a model

Setup checks your key with Anthropic and offers the list of models. Press
Enter to keep the default: the newest fast, low-cost model (Haiku), which suits
most questions and is the cheapest to run. Change it any time:

```
featherlight models              # list models; * marks the one in use
featherlight models use sonnet   # by number, name or full model ID
featherlight models pick         # numbered menu
featherlight models reset        # back to the default
```

The list is saved and fetched again once a week, so most runs make no extra
network call. Details: [docs/MODELS.md](docs/MODELS.md).

## Builds

| Your computer | Build |
| --- | --- |
| Windows 10/11, macOS 13 Ventura or later, any Linux | modern (current Go) |
| Windows 7 SP1 / 8 / 8.1, macOS 10.13 High Sierra to 12 Monterey | legacy (Go 1.20) |

Go 1.21 and later [dropped Windows 7/8 and macOS 10.13/10.14](https://go.dev/doc/go1.21#ports),
and current Go needs macOS 13, so legacy builds are made with Go 1.20. Go 1.20
no longer gets security fixes, so use the modern build if your system allows.
Details, including every download file name, are in
[docs/BUILDING.md](docs/BUILDING.md).

## Building from source

You need Go 1.20 or newer. Release builds use two pinned toolchains (see
[toolchains.env](toolchains.env) and [docs/BUILDING.md](docs/BUILDING.md));
`make toolchains` installs them.

```sh
git clone https://github.com/jaysmith202087/featherlight
cd featherlight
make build          # -> bin/featherlight
./bin/featherlight version
```

Other tasks: `make test`, `make vet`, `make cross` (all modern targets),
`make cross-legacy` (Windows 7 / old macOS builds, needs `go1.20.14`), and
`make gate` (everything that must pass before a merge). Run `make help` for
the full list.

## Contributing

Contributions are welcome — see [CONTRIBUTING.md](CONTRIBUTING.md) and the
[code of conduct](CODE_OF_CONDUCT.md). To report a security problem, see
[SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). Featherlight is an independent project and is not made or
endorsed by Anthropic. "Claude" is a trademark of Anthropic.
