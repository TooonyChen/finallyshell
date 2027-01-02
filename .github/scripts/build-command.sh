#!/usr/bin/env bash
# Builds the finallyshell command (cmd/finallyshell) for a platform into
# resources/, where mygo build and mygo dev find it for the app:
#
#   .github/scripts/build-command.sh linux/amd64
set -euo pipefail

platform=$1
os=${platform%/*} arch=${platform#*/}
ext=
if [ "$os" = windows ]; then ext=.exe; fi
cd "$(dirname "$0")/../.."
CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w" \
  -o "resources/$os-$arch/bin/finallyshell$ext" ./cmd/finallyshell
