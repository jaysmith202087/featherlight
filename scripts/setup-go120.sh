#!/bin/sh
# Install the legacy Go 1.20.14 toolchain as `go1.20.14` on PATH.
#
# The normal way is:
#   go install golang.org/dl/go1.20.14@latest && go1.20.14 download
# This script tries that first, and if the Go module proxy can't be reached
# (as in the daily-build workspace) builds Go 1.20.14 from its source tag on
# GitHub, using the installed Go as the bootstrap compiler.
#
#   sh scripts/setup-go120.sh            # installs into $HOME/sdk/go1.20.14
#   GO120_BIN=/usr/local/bin sh scripts/setup-go120.sh
set -eu

VER=go1.20.14
SDK=${SDK:-$HOME/sdk}
BIN=${GO120_BIN:-/usr/local/bin}

if command -v "$VER" >/dev/null 2>&1 && "$VER" version >/dev/null 2>&1; then
	echo "$VER already installed: $("$VER" version)"
	exit 0
fi

if go install "golang.org/dl/$VER@latest" 2>/dev/null && "$(go env GOPATH)/bin/$VER" download; then
	ln -sf "$(go env GOPATH)/bin/$VER" "$BIN/$VER"
	"$VER" version
	exit 0
fi

echo "module proxy unavailable; building $VER from source"
mkdir -p "$SDK"
if [ ! -x "$SDK/$VER/bin/go" ]; then
	rm -rf "$SDK/$VER"
	git clone --quiet --depth 1 --branch "$VER" https://github.com/golang/go.git "$SDK/$VER"
	(cd "$SDK/$VER/src" && GOROOT_BOOTSTRAP="$(go env GOROOT)" ./make.bash)
fi
ln -sf "$SDK/$VER/bin/go" "$BIN/$VER"
"$VER" version
