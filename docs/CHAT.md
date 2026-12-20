# Chatting in the terminal

Run `featherlight` (or `featherlight chat`) and type. Claude sees the whole
conversation, so you can ask follow-up questions.

```
$ featherlight
Featherlight chat with claude-haiku-4-5-20251001. Type /help for help, /quit to leave.

You: What's a good lightweight Linux for a 2010 netbook?
Claude: ...

You: Which of those works with 1 GB of RAM?
Claude: ...

You: /quit
Bye!
```

Nothing is saved when you leave. (Saving and resuming chats is coming in a
later version.)

## Options

| Option | What it does |
| --- | --- |
| `--model <name>` | Model for this chat only: a number from `featherlight models`, a name such as `sonnet`, or a full model ID. |
| `--max-tokens <n>` | Longest reply to ask for (default: your setting, normally 1024). |
| `--system "<text>"` | Instructions for the whole chat, for example `"Answer in Spanish"`. |

## Commands

| Type | To |
| --- | --- |
| `/help` | Show the commands and editing keys. |
| `/quit` (also `/exit`, `/bye`, `/q`) | Leave. |

A line is only a command when it is a single word after `/`, so a message such
as `/etc/hosts is missing` is sent to Claude as written. More commands
(`/new`, `/model`, `/save` and others) are planned for v0.2.

## Editing keys

On Linux and macOS, Featherlight has its own line editor:

| Key | Does |
| --- | --- |
| Left / Right (Ctrl-B / Ctrl-F) | Move one character |
| Ctrl-Left / Ctrl-Right (Alt-B / Alt-F) | Move one word |
| Home / End (Ctrl-A / Ctrl-E) | Go to the start / end of the line |
| Backspace, Delete | Delete a character |
| Ctrl-W, Alt-Backspace | Delete the word before the cursor |
| Alt-D, Ctrl-Delete | Delete the word after the cursor |
| Ctrl-U / Ctrl-K | Delete to the start / to the end of the line |
| Ctrl-T | Swap the two characters around the cursor |
| Up / Down (Ctrl-P / Ctrl-N) | Earlier messages you typed in this chat |
| Ctrl-L | Clear the screen |
| Ctrl-C | Clear the line; on an empty line, leave |
| Ctrl-D | Leave (on an empty line) |

Lines longer than the window scroll sideways while you type and are shown in
full once you press Enter. Accented letters, Chinese, Japanese, Korean and
emoji are handled, including characters two columns wide.

On Windows the console's own line editing is used: Left/Right, Home/End,
Up/Down and F7 (a list of earlier lines) all work, including on Windows 7.
Press Ctrl-Z and then Enter to leave.

## When something goes wrong

If a reply fails (no connection, Anthropic overloaded, and so on) the error is
explained, and neither your message nor the broken reply is kept in the
conversation, so the chat stays usable. Press Up to get your message back and
send it again.

A reply cut off by the length limit is kept, with a note; ask Claude to
continue, or start again with a larger `--max-tokens`.

## Piping

When input isn't a terminal, each line is sent as a message in the same
conversation and only the replies are printed — handy for scripts:

```
printf 'Name three uses for an old laptop\nNow pick the best one\n' | featherlight chat
```

For a single question, `featherlight ask` (see [ASK.md](ASK.md)) is simpler.

## Known limits (for now)

- Pasting several lines sends each line as its own message. A multi-line
  paste mode is planned (`/attach` and paste mode, v0.2).
- Ctrl-C while Claude is replying ends the program rather than just the reply;
  stopping a single reply is the next item on the roadmap.
- Very long conversations aren't trimmed yet, so they cost more with every
  turn and can eventually hit the model's limit. Trimming and prompt caching
  are planned for v0.2.
