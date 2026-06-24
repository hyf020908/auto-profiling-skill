#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
PREFIX=${PREFIX:-/usr/local}
DESTDIR=${DESTDIR:-}

command -v go >/dev/null 2>&1 || {
  echo "Go 1.22 or newer is required" >&2
  exit 1
}

mkdir -p "$DESTDIR$PREFIX/bin"
cd "$ROOT"
go build -trimpath -ldflags "-s -w" -o "$DESTDIR$PREFIX/bin/autoprof" ./cmd/autoprof
echo "installed $DESTDIR$PREFIX/bin/autoprof"
