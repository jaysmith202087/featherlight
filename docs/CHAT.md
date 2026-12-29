# Chatting in the terminal

Run `featherlight` (or `featherlight chat`) and type. Claude sees the whole
conversation, so you can ask follow-up questions. First time? See
[Getting started](GETTING_STARTED.md).

```
$ featherlight
Featherlight chat with claude-haiku-4-5-20251001. Type /help for help, /quit to leave.

You: What's a good lightweight Linux for a 2010 netbook?
Claude: ...

You: Which of those works with 1 GB of RAM?
Claude: ...

You: /save netbook
Saved 4 messages to /home/jared/.config/featherlight/chats/netbook.json

You: /quit
Bye!
```

Nothing is saved unless you type `/save` (or turn on autosave, below).
Next time, `/load netbook` picks the conversation up where you left off, or
start Featherlight with `featherlight chat --continue` to carry on with the
newest saved chat.

## Saved chats

| Do this | With |
| --- | --- |
| Carry on with your newest saved chat | `featherlight chat --continue` (also `featherlight chats continue`) |
| Carry on with any saved chat | `featherlight chat --resume <number or name>`, `featherlight chats open 2`, or `/load` inside a chat |
| See your saved chats | `featherlight chats` (newest 20; `--all` for every one) |
| Read one in the terminal | `featherlight chats show 1` (Markdown; pipe it to `less` or `more`) |
| Save a Markdown copy | `/export` in a chat, or `featherlight chats export 1 [file.md]` |
| Save every chat automatically | `featherlight setup --autosave on` (off again: `--autosave off`) |

A name with spaces needs no quotes after `featherlight chats open` or `show`,
nor inside a chat; after `--resume` and `chats export` it does.

`--resume` brings back the chat's model and instructions; `--model` or
`--system` on the same command line win over the saved ones. With autosave
on, each chat is saved after every reply (also a reply you stopped), first
under the date and first words; `/save <name>` then renames it rather than
leaving a copy behind. Autosave is off by default so nothing lands on disk
unless you want it to. More about the files: [CHATS.md](CHATS.md).

## Attaching a text file

```
You: /attach ~/Documents/error log.txt
Attached error log.txt, 312 lines, 12 KB (about 3,500 tokens, $0.0004).
It goes with your next message: type your question and press Enter.

You [1 file]: Why does this keep crashing?
```

- **Text files only**, up to 256 KB each, and at most 10 files or 512 KB on
  one message. Logs, code, CSV, Markdown, config files and notes all work. For
  a Word document, a PDF or a spreadsheet, save it as plain text or CSV first.
- No quotes are needed around names with spaces. In many terminals you can
  type `/attach ` and drag the file onto the window.
- Files saved in old Windows encodings or UTF-16 are converted.
- `/attach` alone lists what is waiting; `/detach` removes it (`/detach 2` or
  `/detach notes.txt` removes one). If a message fails, its files stay
  attached. Attach a file again to pick up changes.
- Claude gets the file's contents and its name, not the folder it is in. The
  file with your API key can't be attached, and you are warned if another
  file seems to contain an Anthropic key.
- The file becomes part of the conversation, so it counts towards the cost of
  the following messages too (prompt caching makes that much cheaper). A file
  bigger than the chat's token budget (32,000 tokens, very roughly 110 KB)
  is seen only with the message it goes with; type `/context off` first if
  you want to ask follow-up questions. See [CONTEXT.md](CONTEXT.md).
- `/save` keeps the full text of attached files; `/export` lists only their
  names.

## Several lines in one message

- **Linux and macOS:** just paste. In nearly every terminal the lines stay
  together (each line break shows as `¶` while you edit) and nothing is sent
  until you press Enter. Alt-Enter starts a new line by hand (on macOS
  Terminal, turn on "Use Option as Meta key" for that).
- **Windows, and terminals where each pasted line is sent by itself:** type
  `/paste` first, then paste, then type `/end` on a line by itself:

```
You: /paste Explain this error:
Paste or type your text. Then type /end on a line by itself to send it, or /cancel.
| Traceback (most recent call last):
|   File "app.py", line 3, in <module>
| /end
```

Words after `/paste` go in front of the text, as a question about it. Inside
`/paste`, lines that look like commands are just text. If a message of
several lines fails, `/retry` sends it again. For anything long, `/attach` is
easier.

## Replies

Replies appear word by word as Claude writes them. While you wait for the
first word, `...` is shown.

**Press Ctrl-C to stop a reply.** The chat goes on: you get the `You:`
prompt back straight away. The part of the reply you already saw stays in
the conversation, so Claude knows what it said and you can ask it to go on,
to try again, or to change direction. If you press Ctrl-C before any of the
reply has arrived, your message is dropped as well; press Up to get it back.
At the prompt, Ctrl-C keeps its usual meaning (clear the line, or leave on
an empty line).

**If the connection drops or Claude is busy,** Featherlight waits a few
seconds and tries again, up to 4 times, and shows that in place of the `...`.
Ctrl-C stops the waiting. Details and what the error messages mean:
[NETWORK.md](NETWORK.md).

On a terminal, long lines are wrapped at spaces to fit the window, so words
aren't split across lines. Indented lines and list items (`- item`,
`1. item`) wrap with a hanging indent. Lines inside ``` code blocks are
never wrapped, so code you copy out stays as Claude wrote it. When output
goes to a pipe or a file, the text is passed on exactly as received.

For safety, control characters in a reply (the escape codes that can move
the cursor, change the window title or send commands to some terminals) are
removed before the reply is shown on a terminal.

## Options

| Option | What it does |
| --- | --- |
| `--model <name>` | Model for this chat only: a number from `featherlight models`, a name such as `sonnet`, or a full model ID. |
| `--max-tokens <n>` | Longest reply to ask for (default: your setting, normally 1024). |
| `--system "<text>"` | Instructions for the whole chat, for example `"Answer in Spanish"`. |
| `--continue` | Carry on with the newest saved chat. |
| `--resume <chat>` | Carry on with a saved chat: a number from `featherlight chats`, a name or a file. |

## Commands

Type these at the `You:` prompt.

| Type | To |
| --- | --- |
| `/help` (also `/h`, `/?`) | Show the commands and editing keys. |
| `/attach <file>` | Send a text file with your next message ([details](#attaching-a-text-file)). `/attach` alone lists the files waiting. |
| `/detach [number or name]` | Remove one attached file, or all of them. |
| `/paste [question]` | Paste or type several lines as one message; end with `/end` ([details](#several-lines-in-one-message)). |
| `/retry` (also `/resend`) | Send the last message again if it failed or was stopped before a reply. |
| `/new` (also `/reset`) | Start a new conversation. Claude forgets the earlier messages; the model and any `--system` instructions stay. |
| `/model` | Show the models, with the one in use marked. |
| `/model <name>` | Switch model for the rest of this chat: a number from the list, a name such as `sonnet` or `opus`, or a full ID. Claude still sees the whole conversation. Your default doesn't change (use `featherlight models use <name>` for that). |
| `/save` | Save the conversation. The first time it is named after the date and your first message; after that `/save` updates the same file. |
| `/save <name>` | Save under a name (`/save Trip plans`), or to a path (`/save ~/usb/trip.json`, `/save D:\backup\trip`). |
| `/load` (also `/open`) | List your saved chats, newest first, numbered. |
| `/load <number or name>` (also `/resume`) | Open a saved chat and carry on: `/load 2`, `/load trip plans` (any case), or a path. The last exchange is shown, and the chat's model and instructions come back with it. |
| `/export` (also `/md`) | Save a Markdown copy of the conversation for reading, printing or sharing: next to the saved chat (`Trip plans.md`), or named from the date and first words if the chat isn't saved. |
| `/export <name or path>` | Export under a name in the chats folder, or to a path (`/export ~/Documents/trip`; `.md` is added). Asks before replacing another file. |
| `/clear` (also `/cls`) | Clear the screen. The conversation goes on (use `/new` to start over). |
| `/cost` (also `/usage`, `/tokens`) | Show the tokens sent and received since you started Featherlight and for the last reply, their estimated cost, the current model's prices, and this month's estimated total and cap. |
| `/context [size]` (also `/ctx`, `/budget`) | Show how much of the conversation is sent with each message, the token budget and prompt-cache savings; `/context 20000` or `/context off` changes the budget for this chat. See [CONTEXT.md](CONTEXT.md). |
| `/quit` (also `/exit`, `/bye`, `/q`) | Leave. |

Commands don't care about upper or lower case. A mistyped command gets a
suggestion (`/sav` → "Did you mean /save?").

**Messages that start with `/`.** A line is a command only when its first
word is one of the commands above (or a single unknown word, which gets an
"Unknown command" note). Anything else — `/etc/hosts is missing` — is sent to
Claude as written. To send something that starts with a command word, type
`//` at the start: `//help me` sends `/help me`. Text of several lines is
never a command.

**Nothing is lost by accident.** `/new` and `/load` on a conversation with
unsaved changes ask first: type `/save`, or type the same command again to go
ahead. `/save <name>` asks the same way before replacing a different saved
chat. `/quit` notes when the conversation wasn't saved. (When input is piped
from a script, nothing asks.)

**Where chats are kept.** Saved chats are plain JSON files in the `chats`
folder inside Featherlight's settings folder (`featherlight setup --show`
prints it): `~/.config/featherlight/chats` on Linux,
`~/Library/Application Support/featherlight/chats` on macOS,
`%APPDATA%\featherlight\chats` on Windows. Only you can read them. Copy the
folder to back up your chats or move them to another computer. The file
format is described in [CHATS.md](CHATS.md).

**Tokens and cost.** Every message sends the conversation so far, so
long chats use more tokens per message. Two things keep that in check (both
on by default, details in [CONTEXT.md](CONTEXT.md)): past a budget of 32,000
tokens the oldest messages stop being sent (they stay on screen and in saved
chats), and prompt caching makes the part Claude has already seen cost about
a tenth as much when you reply within 5 minutes. After each reply a dim line such as
`(1,204 in, 310 out, about $0.0028)` shows what it used and the estimated
price; `/cost` shows the totals. If you set a monthly spending cap
(`featherlight cost --cap 5`), the chat warns at 80% and when it is reached,
and once it is reached holds your next message until you send it again
(Up, then Enter). Turn the line off with `featherlight cost --line off`.
These are estimates; your exact spending is on the Usage page of
<https://console.anthropic.com>. Details: [COST.md](COST.md).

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
| Alt-Enter | Start a new line without sending |
| Ctrl-L | Clear the screen |
| Ctrl-C | Clear the line; on an empty line, leave (while Claude is replying: stop the reply) |
| Ctrl-D | Leave (on an empty line) |

Lines longer than the window scroll sideways while you type and are shown in
full once you press Enter. Accented letters, Chinese, Japanese, Korean and
emoji are handled, including characters two columns wide.

On Windows the console's own line editing is used: Left/Right, Home/End,
Up/Down and F7 (a list of earlier lines) all work, including on Windows 7.
Press Ctrl-Z and then Enter to leave.

Colors, characters the Windows 7 console can't draw, and text in old
encodings: see [TERMINAL.md](TERMINAL.md).

## When something goes wrong

If a reply fails (no connection, Anthropic overloaded, and so on) the error is
explained, and neither your message nor the broken reply is kept in the
conversation, so the chat stays usable. Press Up to get your message back and
send it again, or type `/retry`. Attached files stay attached.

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

- On Windows, pasting several lines without `/paste` sends each line as its
  own message.
- One entry can hold 262,144 characters (`/paste`, piped lines and the
  Windows console: 1 MB). Longer ones aren't sent; use `/attach` with a part of the text.
- On Linux and macOS the terminal shows `^C` where you pressed Ctrl-C during
  a reply. That's the terminal's own echo; nothing is wrong.
- When old messages stop being sent (past the context budget) they are
  dropped, not summarized. Repeat anything important, or ask Claude for a
  summary and start a `/new` chat with it.
