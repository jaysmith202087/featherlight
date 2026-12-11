# Known issues

Problems found during the daily builds that are not fixed yet. Newest first.
Remove an entry (or move it to a "Resolved" note in PROGRESS.md) once fixed.

## Open

- **2026-12-11 — Build workspace can't reach proxy.golang.org.** The cloud
  workspace that runs the daily build blocks the Go module proxy, so
  `go install golang.org/dl/go1.20.14@latest` fails there. Workaround used:
  Go 1.20.14 was built from the `go1.20.14` source tag (cloned from GitHub)
  with the installed Go as bootstrap. Each fresh run must repeat this (about
  2 minutes): `sh scripts/setup-go120.sh` automates it. It also means the "modern" toolchain in the workspace is
  whatever Go is pre-installed (1.24.7 on Day 1), not necessarily the newest
  release; CI uses `go-version: stable`, so CI covers the newest Go. Third-party
  modules can't be fetched in the workspace either — another reason to stay on
  the standard library.
- **2026-12-11 — CI does not yet run Go 1.20 or cross-builds.** Planned for
  Day 2 (toolchain pinning). Until then the legacy gate runs only in the daily
  build workspace (`scripts/gate.sh`).
