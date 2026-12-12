#!/bin/sh
# Install a pinned Go toolchain as `go<version>` on PATH (for example
# `go1.20.14`), so the Makefile and scripts/gate.sh can find it.
#
#   sh scripts/setup-go.sh legacy        # version from toolchains.env
#   sh scripts/setup-go.sh modern
#   sh scripts/setup-go.sh 1.22.3        # any explicit version
#
# The normal route is `go install golang.org/dl/goX.Y.Z@latest && goX.Y.Z
# download`. If the Go module proxy can't be reached (as in the daily-build
# workspace), the toolchain is built from its source tag on GitHub, using the
# Go already installed as the bootstrap compiler.
#
# Environment: SDK (default $HOME/sdk) and GO_BIN (default /usr/local/bin).
set -eu

here=$(cd "$(dirname "$0")/.." && pwd)
pin() { sed -n "s/^$1=//p" "$here/toolchains.env" | tr -d '[:space:]'; }

case "${1:-}" in
legacy) ver=$(pin GO_LEGACY_VERSION) ;;
modern) ver=$(pin GO_MODERN_VERSION) ;;
[0-9]*) ver=$1 ;;
*)
	echo "usage: sh scripts/setup-go.sh legacy|modern|<version>" >&2
	exit 2
	;;
esac
[ -n "$ver" ] || { echo "setup-go: no version found" >&2; exit 1; }

VER=go$ver
SDK=${SDK:-$HOME/sdk}
BIN=${GO_BIN:-${GO120_BIN:-/usr/local/bin}}

if command -v "$VER" >/dev/null 2>&1 && "$VER" version >/dev/null 2>&1; then
	echo "$VER already installed: $("$VER" version)"
	exit 0
fi

if GOTOOLCHAIN=local go install "golang.org/dl/$VER@latest" 2>/dev/null &&
	"$(go env GOPATH)/bin/$VER" download; then
	ln -sf "$(go env GOPATH)/bin/$VER" "$BIN/$VER"
	"$VER" version
	exit 0
fi

echo "module proxy unavailable; building $VER from source"
mkdir -p "$SDK"
if [ ! -x "$SDK/$VER/bin/go" ]; then
	rm -rf "$SDK/$VER"
	git clone --quiet --depth 1 --branch "$VER" https://github.com/golang/go.git "$SDK/$VER"
	(cd "$SDK/$VER/src" && GOTOOLCHAIN=local GOROOT_BOOTSTRAP="$(go env GOROOT)" ./make.bash)
fi
ln -sf "$SDK/$VER/bin/go" "$BIN/$VER"
"$VER" version
