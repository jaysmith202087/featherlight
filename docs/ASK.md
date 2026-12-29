# One-shot questions: `featherlight ask`

`featherlight ask` sends Claude a single question and prints the reply as it
arrives. Nothing is saved, and there is no conversation history: each `ask`
starts fresh. For a conversation, run `featherlight` (see [CHAT.md](CHAT.md)).

Before the first question, run `featherlight setup` once to save your API key.

## Examples

```sh
featherlight ask "What is a good way to back up an old laptop?"
featherlight ask --model sonnet "Write a short thank-you note to my neighbour"
featherlight ask --system "Answer in Spanish" "How do I reset a router?"
```

On Windows, use double quotes around the question in the command prompt.

### Piping text in

A `-` among the words means "read piped text here". The question comes first,
then a blank line, then the piped text:

```sh
featherlight ask "Explain this error:" - < error.txt
dmesg | tail -n 20 | featherlight ask "What is wrong with this machine?" -
echo "What is RAM?" | featherlight ask        # no words: the pipe is the question
```

Piped text can be at most 1 MB, so a mistaken pipe can't use up a small
laptop's memory or run up a large bill. UTF-8, UTF-16 and old Windows
encodings all work (see [TERMINAL.md](TERMINAL.md#text-you-pipe-in)); binary
files are refused.

To ask something that begins with a dash, put `--` first:
`featherlight ask -- "-v means verbose?"`.

## Options

Options can go before or after the question.

| Option | Meaning |
| --- | --- |
| `--model <choice>` | Model for this question only: a number from `featherlight models`, a name such as `haiku`, `sonnet` or `opus`, or a full model ID. Without it, your saved choice (or the default, the newest Haiku) is used. |
| `--max-tokens <n>` | Longest reply to ask for (1–128000; the model may allow less). Default: your setting, normally 1024 — about 750 words. |
| `--system <text>` | Instructions for Claude, such as a language or a style. |
| `--no-stream` | Wait for the whole reply, then print it. Useful on links where streaming is unreliable. |
| `--retries <n>` | Times to try again when the connection fails or Claude is busy (0–10; default 3). See [NETWORK.md](NETWORK.md). |
| `--usage` | After the reply, print the model, token counts and estimated cost (on stderr). |

## What you see

- The reply goes to standard output; notes and errors go to standard error,
  so `featherlight ask "..." > answer.txt` saves just the answer.
- **Ctrl-C** stops a reply early. What arrived so far stays on screen and a
  note says it is incomplete.
- On a terminal, `...` shows until the first words arrive, long lines are
  wrapped at spaces to fit the window (code blocks are left alone), and
  control characters are removed. Redirected to a file or pipe, the reply is
  written exactly as received.
- If the reply hit the length limit you'll see a note suggesting a larger
  `--max-tokens`.
- Errors are explained in plain English: a wrong key, no credit, rate
  limits, Anthropic being busy, a retired model (try
  `featherlight models --refresh`), certificate or clock problems, and
  connection trouble.
- A busy API or a dropped connection is tried again a few times before `ask`
  gives up, unless part of the reply has already been printed.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | The reply was printed. |
| 1 | Something failed (no key, network, API error). The reason is on stderr. |
| 2 | The command line was wrong (empty question, unknown option or model). |
| 130 | Stopped with Ctrl-C. |
