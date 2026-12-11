#!/bin/sh
# Quality gate that must pass before anything merges to main:
# gofmt, go vet, go test on the modern and legacy toolchains, and
# cross-builds for every release target.
#
#   GO=go GO_LEGACY=go1.20.14 sh scripts/gate.sh
#
# Set SKIP_LEGACY=1 to skip the Go 1.20 steps (CI runs them in a separate job).
set -eu

GO=${GO:-go}
GO_LEGACY=${GO_LEGACY:-go1.20.14}
OUT=$(mktemp -d)
trap 'rm -rf "$OUT"' EXIT
export CGO_ENABLED=0

step() { printf '\n== %s\n' "$*"; }

step "gofmt"
bad=$(gofmt -l . || true)
if [ -n "$bad" ]; then
	echo "needs gofmt:"; echo "$bad"; exit 1
fi

step "go vet ($($GO version))"
$GO vet ./...

step "go test (modern)"
$GO test -count=1 ./...

for t in windows/386 windows/amd64 darwin/amd64 darwin/arm64 linux/386 linux/amd64 linux/arm linux/arm64; do
	os=${t%/*}; arch=${t#*/}
	step "build $os/$arch (modern)"
	GOOS=$os GOARCH=$arch $GO build -trimpath -o "$OUT/fl-$os-$arch" ./cmd/featherlight
done

if [ "${SKIP_LEGACY:-0}" != 1 ]; then
	step "go vet ($($GO_LEGACY version))"
	$GO_LEGACY vet ./...
	step "go test (legacy)"
	$GO_LEGACY test -count=1 ./...
	for t in windows/386 windows/amd64 darwin/amd64; do
		os=${t%/*}; arch=${t#*/}
		step "build $os/$arch (legacy)"
		GOOS=$os GOARCH=$arch $GO_LEGACY build -trimpath -o "$OUT/fl-$os-$arch-legacy" ./cmd/featherlight
	done
fi

printf '\nGate passed.\n'
