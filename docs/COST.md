# Cost meter and spending cap

Using Claude through the API costs money per token (roughly, per piece of a
word). Featherlight shows what each reply used and estimates what it cost,
keeps a running total per month, and can warn you before you spend more than
you meant to.

Everything here is an **estimate**, made on your computer from the token
counts Claude sends back with each reply and a price list. Your real bill is
on the [Anthropic Console](https://console.anthropic.com) (Usage and Cost
pages). If you want a hard stop, also set a monthly spend limit there.

## In a chat

After each reply a short, dim line shows the tokens and the estimate:

```
Claude: Sure! Here are three ways to speed up an old laptop...
(1,204 in, 310 out, about $0.0028)
```

- **in** is everything sent with the message: Claude has to re-read the whole
  conversation each time, so this grows as a chat goes on.
- **out** is what Claude wrote.

`/cost` shows the totals since you started Featherlight, the last reply, the
prices of the model in use and this month's total. Turn the line off (or back
on) with `featherlight cost --line off` / `--line on`; `/cost` keeps working.

`featherlight ask --usage "..."` prints the same numbers for a single question.

## This month's spending

```
featherlight cost
```

shows the estimated total for this month and up to 11 earlier months:

```
Estimated spending this month (December 2026): $0.42 over 137 replies
Monthly spending cap: $5.00 (8% used)
Earlier months:
  November 2026        $1.10  (402 replies)
```

The totals are kept in `spending.json` in the settings folder
(`featherlight setup --show` prints where). It holds only numbers per month:
no messages, no model names, no times. Months start on the 1st in your local
time. `featherlight cost --reset` sets this month back to zero (earlier
months are kept). Replies from `ask` and from chats both count; replies that
were stopped with Ctrl-C or cut off by a dropped connection count too,
because the tokens were still used.

Only requests made by Featherlight on this computer are counted. Spending
from other computers or other programs using the same key isn't — another
reason the Console is the real record.

## Spending cap

```
featherlight cost --cap 5        # warn at $4 (80%) and at $5 a month
featherlight cost --cap off      # no cap
```

With a cap set:

- When this month's estimate reaches **80%** of the cap, Featherlight shows
  a heads-up once.
- When it reaches the **cap**, it says so, and in an interactive chat the
  next message is held: press Up and Enter to send it anyway (the chat
  won't ask again), or `/quit`. A chat started after the cap was reached says
  so straight away.
- `ask` and chats fed from a script warn on the error output but don't wait:
  there's nobody to answer.

The cap is a warning, not a lock — estimates can be off, and Featherlight
can't see other spending on your key. For a hard limit use the Console.

## Prices

```
featherlight cost --prices
```

lists the price of every model Featherlight knows, in US dollars per million
tokens: input, output, and the prompt-cache write and read prices. The
built-in list was copied from
[Anthropic's pricing page](https://platform.claude.com/docs/en/about-claude/pricing)
on the date shown (`cost.DefaultsDate` in the code) and is updated with
Featherlight.

Model IDs are matched by their start: the price for `claude-haiku-4-5` also
covers `claude-haiku-4-5-20251001`, and the most specific entry wins
(`claude-opus-4-5` before `claude-opus-4`). A model with no price shows its
tokens but no estimate, and its replies are counted separately ("replies from
models with no price").

### Changing prices

Prices change, and you may use a model Featherlight doesn't know yet.

```
featherlight cost --edit-prices
```

creates `prices.json` in the settings folder — a copy of the built-in list —
and prints where it is. Open it in any text editor (Notepad is fine; the file
has Windows line endings on Windows), change numbers or add a model by
copying an entry, and save:

```json
{
  "version": 1,
  "prices": [
    {
      "model": "claude-haiku-4-5",
      "name": "Claude Haiku 4.5",
      "input": 1,
      "output": 5,
      "cache_write": 1.25,
      "cache_read": 0.1
    }
  ]
}
```

| Field | Meaning |
| --- | --- |
| `model` | A model ID, or the start of one. Required. |
| `name` | Name shown in `--prices`. Optional. |
| `input`, `output` | Dollars per million tokens sent / written. |
| `cache_write`, `cache_read` | Dollars per million tokens written to / read from the prompt cache. Leave out to use 1.25 × and 0.1 × `input`. |
| `long_above`, `long` | For models priced by prompt length (Claude Haiku 5.5): requests whose prompt is over `long_above` tokens use the `long` prices for the whole request. |

Your file is laid **over** the built-in list: an entry replaces the built-in
entry for the same `model`, new entries are added, and models you don't
mention keep the built-in price (so they still get updates). A file with
only the one model you care about is fine. Delete the file to go back to
the built-in prices.

If the file has a mistake, `featherlight cost --edit-prices` and
`--prices` say what and on which line, and the built-in prices are used
until it's fixed — estimates never stop working because of a typo.

## Settings

| `config.json` field | Set with | Default |
| --- | --- | --- |
| `spending_cap_usd` | `featherlight cost --cap 5` | none |
| `hide_cost` | `featherlight cost --line off` | `false` (line shown) |

Both are shown by `featherlight setup --show`.

## Not counted (yet)

- Prompt-cache writes are priced at the 5-minute cache rate, which is the
  only one Featherlight uses (chats cache the conversation automatically;
  see [CONTEXT.md](CONTEXT.md), where `/context` also estimates what caching
  saved).
- Prices are the standard Claude API prices: Batch API discounts, US-only
  data residency (1.1×), fast mode and cloud-platform prices (Bedrock,
  Vertex AI) don't apply to Featherlight's requests and aren't modelled.
