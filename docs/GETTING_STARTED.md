# Getting started

This guide takes you from nothing to chatting with Claude on an old laptop.
You don't need to be a programmer; you will type a few short commands.
Allow about ten minutes.

You need:

- a laptop running Windows 7 SP1 or later, macOS 10.13 or later, or Linux,
- an internet connection,
- an Anthropic API key (step 1). Using it costs money, usually a fraction of
  a cent per question with the default model. A claude.ai subscription
  doesn't include it and isn't needed.

## 1. Get an API key

1. On any computer or phone with an up-to-date browser, go to
   <https://console.anthropic.com> and create an account.
2. Add a little credit under **Billing**; $5 lasts a long time with the
   default model. While you're there, you can set a monthly spend limit.
3. Go to <https://console.anthropic.com/settings/keys>, create a key and copy
   it. It starts with `sk-ant-`. It is shown only once.

Treat the key like a bank card: anyone who has it can spend your credit.
If the old laptop can't open that site, carry the key over in a text file on
a USB stick, and delete the file afterwards.

## 2. Download Featherlight

It is one file, with nothing to install. Get it from the
[releases page](https://github.com/jaysmith202087/featherlight/releases).
(If nothing is listed there yet, see
[Building from source](../README.md#building-from-source).)

| Your computer | File |
| --- | --- |
| Windows 7 SP1, 8 or 8.1, 64-bit | `featherlight-windows-amd64-legacy.exe` |
| Windows 7 SP1, 8 or 8.1, 32-bit | `featherlight-windows-386-legacy.exe` |
| Windows 10 or 11, 64-bit | `featherlight-windows-amd64.exe` |
| Windows 10, 32-bit | `featherlight-windows-386.exe` |
| Mac with macOS 10.13 to 12, Intel | `featherlight-darwin-amd64-legacy` |
| Mac with macOS 11 or 12, Apple Silicon | `featherlight-darwin-arm64-legacy` |
| Mac with macOS 13 or later, Intel | `featherlight-darwin-amd64` |
| Mac with macOS 13 or later, Apple Silicon | `featherlight-darwin-arm64` |
| Linux, 64-bit PC | `featherlight-linux-amd64` |
| Linux, 32-bit PC | `featherlight-linux-386` |
| Linux on ARM, 32-bit (Raspberry Pi) / 64-bit | `featherlight-linux-arm` / `featherlight-linux-arm64` |

Not sure whether it's 32-bit or 64-bit?

- **Windows:** press the Windows key and Pause together, and read "System type".
- **Mac:** Apple menu → About This Mac shows the macOS version, and Intel or
  Apple as the processor or chip.
- **Linux:** type `uname -m`. `x86_64` is 64-bit; `i686` or `i586` is 32-bit;
  `armv6l` or `armv7l` is 32-bit ARM; `aarch64` is 64-bit ARM.

## 3. Open it in a terminal

Featherlight runs in a text window. **Don't double-click it yet**: the window
would close before you could read it. (A version you can double-click is
planned.)

**Windows**

1. Make a folder, for example `C:\featherlight`, move the file into it and
   rename it to `featherlight.exe`.
2. Hold Shift, right-click an empty spot in that folder and choose
   **Open command window here** (or **Open PowerShell window here**, or
   **Open in Terminal**).
3. Type `featherlight version` and press Enter. In PowerShell, type
   `.\featherlight version`; put `.\` in front of the other commands too.

If Windows says it protected your PC, that's because the program isn't
signed yet. If you downloaded it from the page above, choose **More info**,
then **Run anyway**.

**Mac**

Open **Terminal** (in Applications → Utilities) and type these lines, using
the name of the file you downloaded:

```sh
cd ~/Downloads
mv featherlight-darwin-amd64-legacy featherlight
chmod +x featherlight
xattr -d com.apple.quarantine featherlight
./featherlight version
```

The `xattr` line tells macOS that you trust this file, because the program
isn't signed yet. "No such xattr" is fine. Put `./` in front of the other
commands in this guide too, or move the file into your path:
`sudo mkdir -p /usr/local/bin && sudo mv featherlight /usr/local/bin/`.

**Linux**

```sh
cd ~/Downloads
mv featherlight-linux-386 featherlight
chmod +x featherlight
./featherlight version
```

To run it from anywhere without the `./`:
`sudo mv featherlight /usr/local/bin/`.

You should see the version and which computers the build is for. If you get
"not a valid Win32 application", "bad CPU type" or "Exec format error"
instead, you have the file for a different kind of computer: check the table
again.

## 4. Save your key

```
featherlight setup
```

Paste the key and press Enter. **Nothing shows while you paste; that's on
purpose.** In the Windows command prompt, paste with a right-click (on
Windows 7, right-click the window and choose Paste).

Featherlight checks the key with Anthropic and saves it in a file only you can
read. Then it lists the models: press Enter to keep the default, the fastest
and cheapest.

## 5. Chat

```
featherlight
```

Type a question and press Enter. Claude remembers the conversation, so
follow-up questions work:

```
You: What can I do with a laptop from 2010?
Claude: Quite a lot! ...
(24 in, 210 out, about $0.0011)

You: Which of those is easiest?
```

The line in brackets shows how much text was used and roughly what it cost.

The handful of things worth knowing:

| To | Do this |
| --- | --- |
| Stop a long reply | Press Ctrl-C. The chat goes on. |
| Leave | Type `/quit` |
| Keep the conversation | Type `/save` before you leave |
| Carry on next time | Start with `featherlight chat --continue` |
| Ask about a text file | Type `/attach` and the file's name, then your question |
| Paste several lines | Type `/paste`, paste, then `/end` on its own line |
| Change the subject | Type `/new`: cheaper, and less confusing for Claude |
| See every command | Type `/help` |

Chats are **not** saved unless you type `/save`. To save every chat
automatically, run `featherlight setup --autosave on` once.

## 6. Keep an eye on the cost

```
featherlight cost            # this month's estimate
featherlight cost --cap 5    # warn me near $5 a month
```

These are estimates, and the cap is a warning. The exact amount, and a hard
limit, are in the [Anthropic Console](https://console.anthropic.com).

## If something goes wrong

| What you see | What to do |
| --- | --- |
| The window closes at once | Start it from a command window (step 3). |
| `'featherlight' is not recognized...` or `command not found` | You're not in its folder: `cd` to it first. In PowerShell, on a Mac or on Linux, add `.\` or `./` in front. |
| No API key is set yet | Run `featherlight setup`. |
| The key is refused | Copy the whole key again from the Console and run `featherlight setup`. |
| No credit | Add credit under Billing in the Console. |
| A certificate or date problem | Check the laptop's date and time first: old batteries make the clock reset. Then install any system updates you can. |
| You seem to be offline | Check the Wi-Fi. On public Wi-Fi, sign in with a browser first. |
| Claude is busy | Wait: Featherlight tries again by itself a few times. |
| Strange or missing characters on Windows 7 | Right-click the title bar → Properties → Font → Lucida Console. See [TERMINAL.md](TERMINAL.md). |
| Each pasted line is sent by itself | Type `/paste` first. |

More about connection messages: [NETWORK.md](NETWORK.md). Still stuck?
[Open an issue](https://github.com/jaysmith202087/featherlight/issues) with
what you typed, what you saw and what `featherlight version` prints. Never
post your API key.

## Removing Featherlight

Run `featherlight setup --show` to see where the settings folder is, delete
that folder (it holds your key and saved chats), then delete the program
itself. Nothing else is left behind. You can cancel the key in the Console.

## Next

- [CHAT.md](CHAT.md): everything the chat can do
- [ASK.md](ASK.md): one-shot questions and scripts
- [All the guides](README.md)
