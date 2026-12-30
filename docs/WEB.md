# The web page

```
featherlight serve
```

starts a small web server on your computer and opens its page in your
browser. The browser only talks to Featherlight, over plain HTTP that never
leaves the laptop, so it can be years out of date: Featherlight makes the
secure connection to Anthropic itself.

> **Being built.** So far the page shows whether your key is set and which
> model is in use, and has a button to stop Featherlight. Chatting on the page
> comes next. Until then, chat in the terminal: see [CHAT.md](CHAT.md).

The window shows a link like this one:

```
  http://127.0.0.1:8899/?code=j07d-2yc2-r5j5
```

If no browser opens, copy the link into one yourself, or go to
`http://127.0.0.1:8899` and type the code. Capitals and dashes don't matter.
Each browser needs the link or the code once; after that the plain address
works until you stop Featherlight or close the browser.

To stop, press Ctrl-C in the window or use the **Stop Featherlight** button.

| Option | What it does |
| --- | --- |
| `--port 9000` | Use another port. `--port 0` picks any free one. |
| `--no-browser` | Only show the link. |

Without `--port`, Featherlight uses 8899, or the next free port (up to 8908)
if that one is busy.

## Who can open it

Whoever opens the page could spend your API credit and read your chats, so:

- **Only this computer can connect.** The server listens on 127.0.0.1, which
  other computers on the network can't reach. There is no option to change
  that yet.
- **Only with the code.** It is random and new each time Featherlight starts.
  Opening the link swaps it for a cookie and takes it out of the address bar.
  Keep the link to yourself while Featherlight runs; afterwards it is useless.
- **Not from other web sites.** A page you have open in another tab can't send
  anything to Featherlight: requests from other sites, for other host names
  or without the page's own hidden token are refused.
- **Your API key never appears on the page.**

Two limits. Another person logged in to the *same computer at the same time*
may be able to see the link in the list of running programs when Featherlight
opens the browser; on a shared computer use `--no-browser`. And browsers send
a cookie to every port on 127.0.0.1, so don't open another person's local web
server in the same browser while Featherlight runs.

## If something goes wrong

| What you see | What to do |
| --- | --- |
| It asks for an access code | Featherlight was restarted, or this is a different browser. Use the newest link in the window. |
| The browser can't connect | Is the Featherlight window still open? If the browser uses a proxy, add 127.0.0.1 to its "no proxy for" list. |
| This page is out of date | The page is from before a restart. Go back and reload it. |
| Port 8899 is busy | Usually another Featherlight window. Both work; close the one you don't need. |
| couldn't use port ... | Leave out `--port`, or use `--port 0`. |
| Couldn't open a browser from here | Normal without a desktop, or over SSH. Open the link yourself. |

Over SSH, forward the port with `ssh -L 8899:127.0.0.1:8899 you@laptop`, then
open the link on your own computer.
