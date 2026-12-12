#!/bin/sh
# Kept for older notes and muscle memory: installs the legacy toolchain.
# Prefer `sh scripts/setup-go.sh legacy`.
exec sh "$(dirname "$0")/setup-go.sh" legacy
