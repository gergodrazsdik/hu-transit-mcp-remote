#!/usr/bin/env bash
# Wait until <base-url>/healthz answers, up to 20 seconds.
# Usage: scripts/wait-healthy.sh <base-url>
set -euo pipefail

base=${1:?usage: wait-healthy.sh <base-url>}
for _ in $(seq 200); do
  if curl -fsS -o /dev/null "$base/healthz" 2>/dev/null; then
    exit 0
  fi
  sleep 0.1
done
echo "error: $base/healthz didn't answer within 20 seconds" >&2
exit 1
