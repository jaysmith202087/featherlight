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
