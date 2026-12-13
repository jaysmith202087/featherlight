#!/bin/sh
# Quality gate that must pass before anything merges to main:
# gofmt, go vet, go test on the modern and legacy toolchains, and
# cross-builds for every release target.
#
#   GO=go GO_LEGACY=go1.20.14 sh scripts/gate.sh
#
# Set SKIP_LEGACY=1 to skip the Go 1.20 steps, SKIP_MODERN=1 to skip the
# modern ones (CI runs them in separate jobs). Set STRICT_TOOLCHAINS=1 to fail,
# not just warn, when a toolchain differs from the pin in toolchains.env.
set -eu

cd "$(dirname "$0")/.."
pin() { sed -n "s/^$1=//p" toolchains.env | tr -d '[:space:]'; }
LEGACY_PIN=$(pin GO_LEGACY_VERSION)
MODERN_PIN=$(pin GO_MODERN_VERSION)

GO=${GO:-go}
GO_LEGACY=${GO_LEGACY:-go$LEGACY_PIN}
OUT=$(mktemp -d)
trap 'rm -rf "$OUT"' EXIT
export CGO_ENABLED=0
export GOTOOLCHAIN=local

# Keep in step with internal/toolchain.Targets (a unit test checks).
MODERN_TARGETS="windows/386 windows/amd64 darwin/amd64 darwin/arm64 linux/386 linux/amd64 linux/arm linux/arm64"
LEGACY_TARGETS="windows/386 windows/amd64 darwin/amd64 darwin/arm64"

step() { printf '\n== %s\n' "$*"; }

# arch_env prints the extra build variables for an architecture:
# GO386=softfloat (CPUs without SSE2) and GOARM=6 (Raspberry Pi Zero/1).
arch_env() {
	case $1 in
	(386) echo GO386=softfloat ;;
	(arm) echo GOARM=6 ;;
	esac
}

# check_pin warns (or fails with STRICT_TOOLCHAINS=1) when a toolchain's
# version differs from its pin.
check_pin() {
	have=$($1 env GOVERSION)
	if [ "$have" != "go$2" ]; then
		msg="$1 is $have, but toolchains.env pins go$2"
		if [ "${STRICT_TOOLCHAINS:-0}" = 1 ]; then
			echo "error: $msg"; exit 1
		fi
		echo "warning: $msg"
	else
		echo "$1 is $have (matches pin)"
	fi
}

cross() { # cross <go> <suffix> <targets>
	for t in $3; do
		os=${t%/*}; arch=${t#*/}
		step "build $os/$arch ($2)"
		# Every package, not just the binary, so code not wired in yet
		# (such as a new internal package) still has to compile everywhere.
		env $(arch_env "$arch") GOOS="$os" GOARCH="$arch" $1 build ./...
		env $(arch_env "$arch") GOOS="$os" GOARCH="$arch" $1 build -trimpath -o "$OUT/fl-$os-$arch-$2" ./cmd/featherlight
	done
}

step "gofmt"
bad=$(gofmt -l . || true)
if [ -n "$bad" ]; then
	echo "needs gofmt:"; echo "$bad"; exit 1
fi

if [ "${SKIP_MODERN:-0}" != 1 ]; then
	step "toolchain (modern)"
	check_pin "$GO" "$MODERN_PIN"
	step "go vet ($($GO version))"
	$GO vet ./...
	step "go test (modern)"
	$GO test -count=1 ./...
	cross "$GO" modern "$MODERN_TARGETS"
fi

if [ "${SKIP_LEGACY:-0}" != 1 ]; then
	step "toolchain (legacy)"
	check_pin "$GO_LEGACY" "$LEGACY_PIN"
	step "go vet ($($GO_LEGACY version))"
	$GO_LEGACY vet ./...
	step "go test (legacy)"
	$GO_LEGACY test -count=1 ./...
	cross "$GO_LEGACY" legacy "$LEGACY_TARGETS"
fi

printf '\nGate passed.\n'
