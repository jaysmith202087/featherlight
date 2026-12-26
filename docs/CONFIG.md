# Settings and your API key

Featherlight needs an Anthropic API key. You create one in the Anthropic
Console at <https://console.anthropic.com/settings/keys>. API use is billed by
Anthropic per message, separately from any Claude.ai plan.

## Saving the key

```
featherlight setup
```

The wizard shows where your settings are kept, then asks you to paste the key.
What you paste is hidden on screen (on Linux, macOS and the Windows console,
including Windows 7). It accepts the key even if you copied extra spaces,
quotes, or a whole `ANTHROPIC_API_KEY=...` line, and it warns you if the key
doesn't start with `sk-ant-` (a key for a different service, for example). If
a key is already saved it asks before replacing it.

Other forms:

| Command | What it does |
|---|---|
| `featherlight setup --show` | Show the settings folder, the key in use (masked, like `sk-ant-...WXYZ`) and where it came from, and the current settings. |
| `featherlight setup --key-stdin` | Save a key read from standard input, with no questions. For scripts and installers: `featherlight setup --key-stdin < key.txt`. |
| `featherlight setup --forget-key` | Delete the saved key. |

Never put the key on the command line itself (`featherlight setup sk-ant-...`):
your shell saves the command in its history. Featherlight refuses it.

## Where things are kept

| System | Settings folder |
|---|---|
| Windows | `%AppData%\featherlight` (for example `C:\Users\you\AppData\Roaming\featherlight`) |
| macOS | `~/Library/Application Support/featherlight` |
| Linux and others | `$XDG_CONFIG_HOME/featherlight`, or `~/.config/featherlight` |

Set `FEATHERLIGHT_HOME` to use another folder, for example a folder on a USB
stick so you can carry Featherlight between computers.

The folder holds:

- `config.json` — settings, safe to share in a bug report (it never contains
  the key). Fields: `version`, `model` (empty means Featherlight's default),
  `max_tokens` (the longest reply to ask for; default 1024), `color`
  (`auto`, `always` or `never`; see [TERMINAL.md](TERMINAL.md)), `autosave`,
  `spending_cap_usd` and `hide_cost` (see [COST.md](COST.md)),
  `context_budget` and `prompt_cache_off` (see [CONTEXT.md](CONTEXT.md);
  set them with `featherlight setup --context` and `--cache`). If the file gets
  damaged, `featherlight setup` moves it to `config.json.broken` and writes
  fresh defaults.
- `api-key` — the key, on one line. Only the first line is used, so a note
  added below it in a text editor is ignored.
- `models.json` — the saved list of models (see [MODELS.md](MODELS.md)). Safe
  to delete; it is fetched again when needed.
- `spending.json` — estimated spending per month (numbers only), for
  `featherlight cost` and the spending cap. Safe to delete (the totals start
  again). `prices.json`, if you created it with `featherlight cost
  --edit-prices`, holds your own prices. See [COST.md](COST.md).
- `chats/` — saved conversations (see [CHATS.md](CHATS.md)).

## How the key is protected

- **File permissions.** On Linux and macOS the key file is created with mode
  `0600` (only you can read or write it) inside a `0700` folder. If the file
  is later made readable by others, Featherlight makes it private again and
  tells you. Some drives (FAT32 USB sticks) can't limit access; Featherlight
  warns you when that happens. On Windows the file sits in your `%AppData%`
  folder, which Windows already keeps private to your user account.
- **Never shown, never logged.** Inside Featherlight the key is held in a type
  that prints only its masked form, and the API client removes it from any
  network error message. Tests check that no command's output contains it.
- **Safe writes.** Files are written to a temporary file and renamed into
  place, so a crash or power cut can't leave half a key behind.

## Environment variable

If `ANTHROPIC_API_KEY` is set, Featherlight uses it instead of the saved key.
This is handy on shared machines (nothing is written to disk) or for trying a
different key. `featherlight setup --show` tells you which one is in use.
