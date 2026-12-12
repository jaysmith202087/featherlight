# Known issues

Problems found during the daily builds that are not fixed yet. Newest first.
Remove an entry (or move it to a "Resolved" note in PROGRESS.md) once fixed.

## Open

- **2026-12-11 — Build workspace can't reach proxy.golang.org.** The cloud
  workspace that runs the daily build blocks the Go module proxy, so
  `go install golang.org/dl/go1.20.14@latest` fails there. Workaround used:
  Go 1.20.14 was built from the `go1.20.14` source tag (cloned from GitHub)
  with the installed Go as bootstrap. Each fresh run must repeat this:
  `sh scripts/setup-go.sh legacy` and `sh scripts/setup-go.sh modern` automate
  it (since Day 2 the pinned modern Go, 1.27.5, is also built from source,
  about 4 minutes, because the workspace ships Go 1.24.7). Run the gate with
  `GO=go1.27.5 STRICT_TOOLCHAINS=1` so it matches CI. Third-party
  modules can't be fetched in the workspace either — another reason to stay on
  the standard library.
