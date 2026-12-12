# Changelog

All notable changes to Featherlight are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Repository setup: Go module, MIT license, README, contributing guide, code
  of conduct, security policy, Makefile and CI (gofmt, vet, tests).
- `featherlight help` and `featherlight version` (version, commit, build date,
  Go version, OS/arch, and whether it is a legacy or modern build).
- `scripts/gate.sh`: the pre-merge quality gate (gofmt, vet, tests on Go 1.20
  and current Go, cross-builds for all eight targets).
- Two pinned toolchains in `toolchains.env`: legacy Go 1.20.14 and modern
  Go 1.27.5. `scripts/setup-go.sh` installs either; `make toolchains` both.
- CI builds and tests both flavors from the pins, uploads the release
  binaries as artifacts, and runs a non-blocking canary on the newest Go.
- Legacy builds for Apple Silicon Macs on macOS 11–12
  (`featherlight-darwin-arm64-legacy`).
- `featherlight version` says which computers the build is for and warns
  on legacy builds that Go 1.20 gets no security fixes.
- `internal/toolchain`: the release target matrix and a test that keeps
  go.mod, the Makefile, the gate and CI in step with it.
- docs/BUILDING.md.

### Changed

- Legacy macOS builds now cover macOS 10.13–12, because Go 1.27 needs
  macOS 13.
- 32-bit x86 builds use `GO386=softfloat` (CPUs without SSE2) and 32-bit ARM
  builds use `GOARM=6` (Raspberry Pi Zero/1).
