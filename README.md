# Featherlight

**Chat with Claude on old laptops.** Featherlight is a free, open-source
(MIT) program that lets you talk to Claude from machines too old for
claude.ai — Windows 7 SP1, macOS 10.13 High Sierra, 32-bit Linux netbooks —
using your own Anthropic API key.

> **Status: beta, `v0.2.0-beta` (Day 17 of a 60-day build).** The terminal chat
> is complete; the light web page comes in v0.3 and v1.0 is planned for
> Day 60. Not yet tested on real Windows 7 or old Mac hardware, so expect
> rough edges. Follow along in [PROGRESS.md](PROGRESS.md); the full roadmap is
> in [PLAN.md](PLAN.md).

## What it is

- **One small file.** A single program under 15 MB using around 30 MB of RAM.
  No installer, no runtime, no Electron.
- **Terminal chat.** Run `featherlight` and type — works even in the Windows 7
  command prompt.
- **Light web page (coming in v0.3).** `featherlight serve` opens a page in any
  browser on the laptop, even an outdated one, with or without JavaScript. The
  server works already; chatting on the page is being built. See
  [docs/WEB.md](docs/WEB.md).
- **Your key, your disk.** You use your own Anthropic API key and pay only for
  what you use. Chats are saved as plain files on your computer. No telemetry.

Featherlight does the heavy lifting — the secure connection to Anthropic,
streaming, history — so the old machine only has to show text.

## Quick start

**New to this? The [getting started guide](docs/GETTING_STARTED.md) goes step
by step**, including which file to download and how to get a key.

Download the file for your computer from the
[releases page](https://github.com/jaysmith202087/featherlight/releases), or
[build it from source](#building-from-source). Then:

```
featherlight setup          # paste your API key once
featherlight                # chat; /help lists the commands, /quit leaves
```

What the chat does:

- **Remembers the conversation**, streams replies as they are written, and
  stops one with Ctrl-C without leaving.
- **Keeps chats** when you want: `/save` and `/load`, or
  `featherlight chat --continue`; `/export` for a Markdown copy;
  `featherlight setup --autosave on` to save every chat.
- **Takes files and long pastes**: `/attach notes.txt`, `/paste`.
- **Shows what it costs**: tokens and an estimated price after each reply,
  `featherlight cost` for the month, `featherlight cost --cap 5` for a warning.
  Old messages are trimmed and the rest cached so long chats stay affordable.
- **Copes with bad connections**: tries again by itself and explains errors in
  plain English.
- **Works on old consoles**: plain text on Windows 7, look-alikes for
  characters it can't draw.

For a single question, or in scripts:

```
featherlight ask "What can I do with an old laptop?"
featherlight ask --model sonnet "Explain this error:" - < error.txt
```

All the guides: [docs/](docs/README.md). The ones you're most likely to
want are [chatting](docs/CHAT.md), [costs](docs/COST.md) and
[connection problems](docs/NETWORK.md).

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
