# Saved chat files

`/save` in a chat writes the conversation to one JSON file; `/load` reads it
back (see [CHAT.md](CHAT.md#commands)). The files are meant to be easy to
back up, read and move between computers, so the format is small and
documented here.

## Where

By default in the `chats` folder inside Featherlight's settings folder
(`featherlight setup --show` prints it as "Saved chats"). `/save <path>` and
`/load <path>` work with any other place, such as a USB stick. Files are
created readable only by you (mode 0600, folder 0700, on Linux and macOS),
and written through a temporary file, so a crash or power cut never leaves
half a file.

## Format (version 1)

```json
{
  "format": "featherlight-chat",
  "version": 1,
  "title": "What's a good lightweight Linux for a 2010 netbook?",
  "model": "claude-haiku-4-5-20251001",
  "system": "Answer briefly",
  "created": "2026-12-23T16:41:00Z",
  "updated": "2026-12-23T16:52:10Z",
  "messages": [
    {"role": "user", "content": [{"type": "text", "text": "What's a good ..."}]},
    {"role": "assistant", "content": [{"type": "text", "text": "Try ..."}]}
  ]
}
```

| Field | Meaning |
| --- | --- |
| `format` | Always `featherlight-chat`; other JSON files are refused. |
| `version` | Format version. A file from a newer Featherlight is refused with a message asking you to update, rather than half-read. |
| `title` | Short title, from the first message unless set otherwise. Optional. |
| `model` | Model the chat used last; `/load` switches back to it. Optional. |
| `system` | Instructions for Claude (`--system`). Optional. |
| `created`, `updated` | When the chat was first and last saved (UTC). |
| `messages` | The conversation, in the Messages API's own shape. |

`messages` must alternate `user` and `assistant`, start with `user` and end
with `assistant`, and each message holds only non-empty `text` blocks. These
are the rules the API needs for the next message to be accepted, so a file
that breaks them (for example after a hand edit) is refused with a message
naming the bad message, and the conversation you had open is kept.

Other limits when reading: 8 MB per file; a UTF-8 byte-order mark (Notepad)
is fine. Text from a saved file is shown with control characters removed,
like any reply, so a file can't send escape codes to your terminal.

## File names

`/save Trip plans` makes `Trip plans.json`: case and spaces are kept, and
characters Windows, macOS or Linux refuse in file names (`<>:"/\|?*`) become
`-`. Names are cut at 60 characters, and Windows device names (`CON`, `NUL`,
`COM1`...) get `-chat` added. `/save` with no name uses the date, time and
first words: `2026-12-23 1641 What's a good lightweight Linux.json`. `/load`
finds names in any case.

## Code

`internal/chats` (format, checks, names, listing; tests in
`chats_test.go`) and `internal/cli/slash.go` (the chat commands; tests in
`slash_test.go`).
