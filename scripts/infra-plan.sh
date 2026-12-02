#!/usr/bin/env bash
# Plan infra/app with the identity in the ARM_* environment and check the plan with Checkov.
# Usage: scripts/infra-plan.sh <out-dir> [--lock]
#
# Writes to <out-dir>:
#   prod.tfplan       the plan, encrypted with the prod state key
#   prod.plan.json    the plan as JSON: plaintext, keep it on the runner
#   prod.summary.md   counts and addresses only (scripts/plan-summary.sh)
# and prints `state=present|missing` and `changes=<n>` (for $GITHUB_OUTPUT).
#
# The plan identity can only read the state, so plans run with -lock=false unless --lock is
# given (the apply identity). The plan text is never printed: workflow logs of a public repo are
# public. Before the first apply there's no state, and `tofu init` wants to write an empty one,
# which the plan identity can't: without --lock that's reported as state=missing (exit 0, no
# plan), and the first apply plans with --lock.
set -euo pipefail

if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
  echo "usage: $0 <out-dir> [--lock]" >&2
  exit 2
fi
mkdir -p "$1"
out=$(cd "$1" && pwd)
lock=false
if [ "${2:-}" = --lock ]; then
  lock=true
fi
root=infra/app

echo "infra-plan: init" >&2
if ! tofu -chdir="$root" init -input=false -no-color -lockfile=readonly -reconfigure >/dev/null 2>"$out/init.err"; then
  if [ "$lock" = false ] && grep -q 'failed to lock azure state' "$out/init.err" && grep -q 'BlobNotFound' "$out/init.err"; then
    echo "infra-plan: no state yet; the first apply creates it" >&2
    # shellcheck disable=SC2016  # the backticks are Markdown code spans
    printf '#### infra/app\n\nNo state yet, so no plan: the first `infra-apply` run creates it.\n' >"$out/prod.summary.md"
    echo "state=missing"
    echo "changes=0"
    exit 0
  fi
  cat "$out/init.err" >&2
  exit 1
fi

echo "infra-plan: plan (lock=$lock)" >&2
if ! tofu -chdir="$root" plan -input=false -no-color -lock="$lock" -out="$out/prod.tfplan" >"$out/plan.log"; then
  # Errors went to stderr; the plan log may hold values, so it stays unprinted.
  echo "infra-plan: plan failed" >&2
  exit 1
fi
tofu -chdir="$root" show -json "$out/prod.tfplan" >"$out/prod.plan.json"

echo "infra-plan: checkov" >&2
# Checkov doesn't map plan resources back to their inline `#checkov:skip` comments, so the plan
# tier skips every check waived anywhere in the root; infra-static checks each waiver in place.
skips=$(grep -rhoE '#checkov:skip=[A-Z0-9_]+' "$root" --include='*.tf' | cut -d= -f2 | sort -u | paste -sd, -)
checkov --file "$out/prod.plan.json" --framework terraform_plan ${skips:+--skip-check "$skips"} \
  --quiet --compact --skip-download >&2

scripts/plan-summary.sh "$out/prod.plan.json" "infra/app" >"$out/prod.summary.md"

changes=$(jq '[.resource_changes[]? | select(.change.actions != ["no-op"] and .change.actions != ["read"])] | length' "$out/prod.plan.json")
echo "state=present"
echo "changes=$changes"
