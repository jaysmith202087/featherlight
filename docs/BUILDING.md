# Building Featherlight

Featherlight is built with **two pinned Go toolchains**. The exact versions
live in [`toolchains.env`](../toolchains.env); the Makefile, the quality gate
(`scripts/gate.sh`), CI and a unit test (`internal/toolchain`) all read or
check that one file, so a version bump is a one-line change.

| Flavor | Go | Runs on |
| --- | --- | --- |
| **modern** | current release (`GO_MODERN_VERSION`) | Windows 10/11, macOS 13 Ventura and later, Linux (kernel 3.2+) |
| **legacy** | Go 1.20 (`GO_LEGACY_VERSION`) | Windows 7 SP1, 8, 8.1; macOS 10.13 High Sierra to 12 Monterey |

Why two? [Go 1.21 dropped Windows 7/8 and macOS 10.13/10.14](https://go.dev/doc/go1.21#ports),
and [Go 1.27 requires macOS 13](https://go.dev/doc/go1.27). Go 1.20 is the last
release that still runs on the oldest systems, so legacy binaries are built
with it. Linux needs no legacy build: modern Go still supports kernel 3.2.

Go 1.20 no longer receives security fixes. Legacy downloads are labelled
`-legacy`, `featherlight version` prints a warning on them, and the code must
keep the legacy-specific path small. Prefer the modern build wherever the OS
allows.

## Release targets

| File | Flavor | For |
| --- | --- | --- |
| `featherlight-windows-386.exe` | modern | Windows 10/11, 32-bit |
| `featherlight-windows-amd64.exe` | modern | Windows 10/11, 64-bit |
| `featherlight-darwin-amd64` | modern | macOS 13+, Intel |
| `featherlight-darwin-arm64` | modern | macOS 13+, Apple Silicon |
| `featherlight-linux-386` | modern | 32-bit Linux PCs |
| `featherlight-linux-amd64` | modern | 64-bit Linux PCs |
| `featherlight-linux-arm` | modern | 32-bit ARM Linux (Raspberry Pi) |
| `featherlight-linux-arm64` | modern | 64-bit ARM Linux |
| `featherlight-windows-386-legacy.exe` | legacy | Windows 7 SP1/8/8.1, 32-bit |
| `featherlight-windows-amd64-legacy.exe` | legacy | Windows 7 SP1/8/8.1, 64-bit |
| `featherlight-darwin-amd64-legacy` | legacy | macOS 10.13–12, Intel |
| `featherlight-darwin-arm64-legacy` | legacy | macOS 11–12, Apple Silicon |

Build settings chosen for the widest hardware reach:

- **32-bit x86 uses `GO386=softfloat`**, so the binaries also run on CPUs
  without SSE2 (Pentium III, Athlon XP). Featherlight does almost no floating
  point, so this costs nothing noticeable.
- **32-bit ARM uses `GOARM=6`**, so it also runs on a Raspberry Pi Zero/1.
- **`CGO_ENABLED=0`**: fully static binaries with no C library dependency.
- **`GOTOOLCHAIN=local`**: a newer `go` command never silently downloads a
  different toolchain during a build.

The list of targets is defined once in `internal/toolchain` (`Targets()`); the
Makefile and the gate repeat it, and a unit test fails if they drift apart.

## Installing the toolchains

```sh
make toolchains            # or, one at a time:
sh scripts/setup-go.sh legacy
sh scripts/setup-go.sh modern
```

This installs `go1.20.14` (and the pinned modern Go) on your `PATH` using the
official `golang.org/dl` wrappers. Where the Go module proxy can't be reached,
the script builds the toolchain from its source tag on GitHub instead, using
whatever Go you already have as the bootstrap (a few minutes each).

Your everyday `go` can be any recent release; the gate warns if it differs
from the modern pin, and CI (`STRICT_TOOLCHAINS=1`) fails if it does.

## Everyday commands

```sh
make build           # bin/featherlight for this machine
make test            # go test with your go
make test-legacy     # go test with go1.20.14
make cross           # all modern release binaries into dist/
make cross-legacy    # all legacy release binaries into dist/
make gate            # everything that must pass before merging
```

## CI

`.github/workflows/ci.yml` reads `toolchains.env` and runs:

- **modern** — race tests, then the gate with `SKIP_LEGACY=1`, then uploads
  the modern binaries as a build artifact;
- **legacy** — the gate on Go 1.20 with `SKIP_MODERN=1`, then uploads the
  legacy binaries;
- **canary** — vet and tests on the newest stable Go, allowed to fail, so a
  needed bump of the modern pin shows up early.

## Bumping a pin

1. Edit `toolchains.env` (the legacy pin must stay a Go 1.20.x release; a unit
   test enforces it, and `go.mod` must keep `go 1.20`).
2. `sh scripts/setup-go.sh modern` and `make gate`.
3. Note the bump in `CHANGELOG.md`.
