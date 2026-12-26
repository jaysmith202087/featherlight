# Long chats: the context budget and prompt caching

Claude doesn't remember anything between messages by itself. To carry on a
conversation, Featherlight sends **the whole conversation so far** with each
new message. That is what lets Claude refer back to earlier answers, but it
also means every message in a long chat costs more than the one before.

Featherlight keeps long chats affordable in two ways. Both are on by default
and both only affect chats (`featherlight chat`); `featherlight ask` sends one
question and nothing else.

## The context budget

The budget is the most tokens of conversation sent with each message. The
default is **32,000 tokens** — roughly 25 pages of text, plenty for most
chats. When a conversation grows past it, the oldest messages stop being
sent. They are **not deleted**: they stay on screen, in `/save`d and
autosaved chats, and in Markdown exports. Claude simply no longer sees them,
as if they had scrolled out of its memory. You get a one-line note when it
happens:

```
(The conversation is now over the 32,000-token budget, so the oldest 6 messages are
no longer sent: Claude sees the newest 9. Everything stays on screen and in saved
chats. /context shows more.)
```

Details:

- Messages are dropped in pairs (your message and Claude's reply), oldest
  first, so what is sent always starts with one of your messages.
- Once over the budget, Featherlight trims down to **three quarters** of it
  (24,000 tokens by default), not just under it. The next few messages then
  fit without trimming again, which keeps the prompt cache (below) working.
- Your newest message is always sent, even if it is bigger than the whole
  budget on its own (you get a note). The budget is about cost; if the model
  can't take a message that long, the API says so.
- `--system` instructions are always sent and count towards the budget.
- Token counts are estimates made on your computer, without an extra request:
  Featherlight starts with a deliberately high guess (about 3.5 characters
  per token for English, one token per character for other scripts) and
  corrects it using the real counts the API reports after each reply.

If something from early in a long chat matters, say it again (or ask Claude
to summarize the chat so far, then `/new` and paste the summary in).

### Changing the budget

| What | How |
| --- | --- |
| See what is sent now | `/context` in a chat |
| This chat only | `/context 20000` (also `20k`, `20,000`), `/context off`, `/context default` |
| Every chat | `featherlight setup --context 20000`, `--context off`, `--context default` |
| Check the setting | `featherlight setup --show` (the `Context budget:` line) |

Budgets go from 2,000 to 1,000,000 tokens. `off` always sends the whole
conversation, until the model's own limit (about 200,000 tokens for current
models). It is stored as `"context_budget"` in `config.json` (a number of
tokens, `-1` for off; missing means the default).

Changing the budget in a chat starts counting again from the oldest message,
so raising it lets Claude see older messages again from your next message.

## Prompt caching

Anthropic's API can remember the start of a request for a few minutes. When
the next request starts the same way, that part is read from the cache for
**about a tenth of the usual price**. Writing to the cache costs a quarter
more than normal input, once.

A chat is the perfect case: every message resends the same conversation plus
one new message. Featherlight marks the end of each request for caching, so
the next message reads everything before it from the cache and pays full
price only for the new part.

- The cache lasts **5 minutes** after it was last used. Reply within 5
  minutes and you get the discount; after a longer break the conversation is
  written to the cache again (at the 25% extra) on your next message.
- Short conversations are too small to cache: models need at least about
  1,000 to 4,000 tokens (it depends on the model) before anything is cached.
  Below that nothing changes and nothing extra is charged.
- After each reply the cost line shows how much came from the cache, for
  example `(5,312 in (5,000 from cache), 210 out, about $0.0021)`.
- `/context` shows the last reply's cache use and an estimate of the money
  caching has saved in this session. `/cost` shows cached tokens too, and the
  cost estimates and monthly total always use the cache prices.
- Trimming changes the start of the conversation, so the first message after
  a trim writes the cache again. That's why trimming goes down to three
  quarters of the budget: it happens rarely.
- Saved chats never contain anything cache-related; caching only affects
  what is sent.

Turn it off with `featherlight setup --cache off` (and on again with
`--cache on`); it is stored as `"prompt_cache_off": true` in `config.json`.
You might turn it off if you usually leave long gaps between messages in big
chats, where the cache would be written but rarely read.

If the API refuses caching (an old model, or a proxy or account that doesn't
allow it), Featherlight sends the message again without it, says so once,
and leaves caching off for the rest of that chat.

## Why not count tokens exactly?

The API has a token-counting endpoint, but using it would add a network
round trip before every message — slow on the old laptops and connections
Featherlight is made for. The estimate only decides when to trim, and it is
corrected after every reply, so it is close enough.
