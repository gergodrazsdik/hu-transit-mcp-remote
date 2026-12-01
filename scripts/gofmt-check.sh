#!/bin/sh
# Fail when any of the given Go files (or the whole tree, without arguments)
# isn't gofmt-formatted. gofmt -l itself exits 0 either way.
# Usage: scripts/gofmt-check.sh [files...]
set -eu

if [ "$#" -eq 0 ]; then
  set -- .
fi

unformatted=$(gofmt -l "$@")
if [ -n "$unformatted" ]; then
  printf '%s\n' "$unformatted"
  echo "error: not gofmt-formatted; run 'just fmt'" >&2
  exit 1
fi
