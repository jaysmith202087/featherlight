# Slow and flaky connections

Old laptops often sit on weak Wi-Fi, phone hotspots or slow lines.
Featherlight expects that: short problems are retried for you, and longer ones
are explained in plain English.

## Trying again

When a message can't be delivered, Featherlight waits a moment and sends it
again, up to 4 tries in all. In a terminal the `...` changes to say so, and
the note disappears once Claude answers:

```
Claude: Claude is busy. Trying again in 4 seconds, try 3 of 4
```

(When output goes to a file or pipe, the note is a line on standard error, so
`featherlight ask "..." > answer.txt` still holds only the answer.)

| Problem | Tried again? | Waits |
| --- | --- | --- |
| Connection dropped, timed out or refused; no network | Yes | about 1, 2, then 4 seconds |
| Claude is busy (overloaded), or a problem on Anthropic's side | Yes | about 2, 4, then 8 seconds |
| Rate limit | Yes | the same, or as long as Anthropic asks, up to a minute. If it asks for more, you are told how long and nothing is retried. |
| Wrong key, no credit, unknown model, message too large | No | trying again can't help |
| Certificate or clock problem, Wi-Fi login page, proxy password | No | needs fixing first |
| The computer can't look up the address at all ("no such host") | No | you are told right away that you're probably offline |
| Part of the reply is already on screen | No | see below |

- **Ctrl-C** stops the waiting as well as a reply. In a chat, Up brings your
  message back.
- No new try starts more than 2 minutes after the first one.
- `featherlight ask --retries 0` never tries again (handy in scripts);
  `--retries 10` is the most.
- `featherlight models` and the key check in `featherlight setup` try twice,
  then carry on with the saved model list or save the key unchecked.

**Cost.** Requests turned away because of a rate limit or overload aren't
answered, so they normally cost nothing. If a connection drops after Claude
has started, Anthropic may still bill the tokens used. Featherlight counts
the ones it was told about in `/cost` and `featherlight cost`; it can't know
about a reply that was lost before its first byte arrived.

## Replies cut off half-way

A reply can't be picked up where it broke off, and asking again would give a
differently worded answer and be billed again. So once any of it is on
screen Featherlight doesn't retry by itself: it says the reply is incomplete,
and in a chat you press Up and Enter to send the message again. The incomplete
exchange isn't kept in the conversation.

## Time limits

| Limit | Value |
| --- | --- |
| Connecting | 20 seconds |
| Setting up the secure connection | 30 seconds (slow processors need a while) |
| Silence while a reply streams | 90 seconds. Claude sends small signals while thinking, so a longer silence means the connection is gone. There is no limit on the total length. |
| `ask --no-stream` | 5 minutes for the whole reply |
| Extra time for big messages | 1 second per 4 KB sent (up to 5 minutes), so a long piped file on a slow line isn't mistaken for a dead one |

Unused connections are closed after a minute, and after any connection
problem the next try opens a new one. This avoids sending into a connection
that died while the laptop slept or changed networks.

## What the messages mean

| Message | What to do |
| --- | --- |
| You seem to be offline | Check the Wi-Fi switch or network cable. |
| Couldn't find the API server | Usually offline too. On public Wi-Fi, open a web page in a browser: you may need to sign in. |
| Something answered instead of the API | A Wi-Fi login page or proxy. Sign in with your browser. |
| Couldn't connect through the proxy | The `HTTPS_PROXY` environment variable points at a proxy that doesn't answer. Fix or remove it. |
| The proxy wants a user name and password | Set `HTTPS_PROXY` to `http://user:password@server:port`. |
| The connection timed out / dropped | Move closer to the router or try later; `--max-tokens` with a smaller number gives shorter replies. |
| This computer's certificate or date problems | Fix the clock first; then install system updates. |
