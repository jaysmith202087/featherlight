# Terminals, consoles, colors and characters

Featherlight runs in whatever text window the laptop has: the Windows 7
command prompt, PowerShell, Windows Terminal, macOS Terminal, an xterm on a
2008 netbook. This page explains what it does differently in each and how to
change it.

## Colors

In a chat, `You:` is bold green, `Claude:` bold magenta and error messages
red. Only the eight basic colors are used, chosen to read on both dark and
light backgrounds. Nothing else is colored, and replies themselves are
plain text.

Colors are used only where the window understands them:

| Window | Colors |
|---|---|
| Linux and macOS terminals | yes (not when `TERM=dumb` or unset) |
| Windows 10 and 11 console, Windows Terminal | yes: Featherlight turns on the console's ANSI support while it runs and turns it off again when it ends |
| Windows 7, 8 and 8.1 console | no: that console has no ANSI support, so output is plain |
| Windows 7 with ANSICON or ConEmu | yes |
| Output to a pipe or a file | no |

To change this, set `FEATHERLIGHT_COLOR` to `never`, `always` or `auto`
(the default), or add `"color": "never"` (or `"always"`) to `config.json`
(see [CONFIG.md](CONFIG.md)). Setting
[`NO_COLOR`](https://no-color.org) to anything turns colors off as well.
The environment variables win over the settings file; `FEATHERLIGHT_COLOR`
wins over `NO_COLOR`. `always` sends color codes even into pipes and onto a
Windows 7 console, where they show up as junk like `←[31m`, so use it only
for terminals Featherlight doesn't recognise.

`featherlight setup --show` has a `Colors:` line that says which mode is in
force, where it came from, and whether this window gets colors.

## Characters Windows can't draw

Text travels as Unicode the whole way: Featherlight writes to the Windows
console with the console's Unicode API, so the console's code page doesn't
matter and you don't need `chcp 65001` (on Windows 7 that setting breaks
other programs, so don't). Output sent to a pipe or a file is UTF-8.

What the console can *draw* is another matter:

- The classic Windows console (Windows 7 to 11, outside Windows Terminal)
  can't draw emoji or other characters outside Unicode's Basic Multilingual
  Plane, whatever the font.
- With a **raster font** ("Raster Fonts", the Windows 7 default for the
  command prompt) it can only draw the characters of the console's code page,
  usually 437 or 850: no curly quotes, no long dashes, no `…`, no Polish or
  Czech letters.

Featherlight checks the font and code page when it starts, and characters in
Claude's replies that the console can't draw are shown as plain look-alikes
instead of `?`:

| Claude wrote | Shown as |
|---|---|
| `—` `–` | `--` `-` |
| `“ ” ‘ ’` | `" " ' '` |
| `…` `•` `→` `≤` `≠` | `...` `*` `->` `<=` `!=` |
| `✅` `❌` `✓` | `[v]` `[x]` `v` |
| `ő` `ł` `ž` `Æ` | `o` `l` `z` `AE` |
| emoji | (left out) |
| anything else | `?` |

Only what you see changes: Claude's reply is kept exactly as written in the
conversation, and replies sent to a pipe or a file are never changed.

For the best result on Windows 7, right-click the window's title bar →
**Properties** → **Font** and pick **Lucida Console** or **Consolas**. With
those, accented letters, Greek, Cyrillic and most symbols show as they are.
Windows Terminal (Windows 10 and 11) draws everything, emoji included.

Featherlight's own messages are plain ASCII, so they look right everywhere.

## Window width

Replies are wrapped to the window width (see [CHAT.md](CHAT.md)). On Windows
the width of the visible window is used (not the wider buffer that Windows 7
scrolls sideways), so resize the window before a long reply if you want
longer lines.

## Text you pipe in

`featherlight ask -` and piped chats accept text that isn't UTF-8, as old
Windows programs save it:

- **UTF-16** files with a byte-order mark, which PowerShell 5 writes for
  `>` and `Out-File`, are converted.
- Text that isn't valid UTF-8 is read in the system's legacy code page:
  the Windows "ANSI" code page on Windows (Windows-1252 in Western Europe and
  the Americas, Windows-1251 for Cyrillic, and so on), and Windows-1252 on
  Linux and macOS. A note on stderr says so, for example
  `(The piped text isn't UTF-8; it was read as Windows-1252.)`.
- Binary files (pictures, programs, archives) are refused.

Typed text needs nothing: the Windows console hands Featherlight Unicode
directly, and Linux and macOS terminals use UTF-8.

PowerShell 5 converts text it pipes *to* a program to its `$OutputEncoding`,
which is ASCII by default, so accented letters arrive as `?` before
Featherlight sees them. Run `$OutputEncoding = [Text.Encoding]::UTF8` first,
or let `cmd.exe` read the file: `cmd /c "featherlight ask - < notes.txt"`
(PowerShell itself has no `<`).
