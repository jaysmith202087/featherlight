# Security

Featherlight holds an Anthropic API key, which is effectively money, so we
take security reports seriously.

## Reporting a problem

Please **do not** open a public issue for a security problem. Use GitHub's
private vulnerability reporting instead: on the repository page, go to
**Security → Report a vulnerability**. We aim to reply within 7 days.

## What we promise about your key

- The key is stored only on your computer, in a file readable only by your
  user account (from Day 5 of the build), or read from the
  `ANTHROPIC_API_KEY` environment variable.
- The key is sent only to the Anthropic API over HTTPS.
- The key is never written to logs, error messages or chat files.
- The local web page binds to 127.0.0.1 by default, so other machines on your
  network cannot reach it unless you turn that on.

## Supported versions

Until v1.0, only the latest release gets fixes. Legacy builds (Go 1.20, for
Windows 7/8 and macOS 10.13–10.14) are built with a toolchain that no longer
receives Go security updates; use a modern build wherever your OS allows.
