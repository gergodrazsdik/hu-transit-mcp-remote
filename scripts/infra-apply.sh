#!/usr/bin/env bash
# Apply infra/app with the apply identity in the ARM_* environment.
# Usage: scripts/infra-apply.sh <plan-dir> <present|missing>
#
# The second argument is what the plan job found (infra-plan.sh's state=). present: applies
# <plan-dir>/prod.tfplan, the saved plan from the plan job, and fails without it. OpenTofu refuses
# a plan whose state has changed since, so what was reviewed is what gets applied. missing: no
# state yet, so the read-only plan identity couldn't plan; it plans here with the state lock
# (Checkov included) and applies that.
#
# The apply output names resources with their IDs and values, so it goes to a file; only the
# "Apply complete" line and the dg-dns entry are printed. Errors still reach the log on stderr.
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <plan-dir> <present|missing>" >&2
  exit 2
fi
mkdir -p "$1"
dir=$(cd "$1" && pwd)
root=infra/app

case $2 in
  present)
    if [ ! -f "$dir/prod.tfplan" ]; then
      echo "infra-apply: the saved plan is missing; refusing to apply anything else" >&2
      exit 1
    fi
    echo "infra-apply: init" >&2
    tofu -chdir="$root" init -input=false -no-color -lockfile=readonly -reconfigure >/dev/null
    ;;
  missing)
    if [ -f "$dir/prod.tfplan" ]; then
      echo "infra-apply: a saved plan, but the plan job found no state; refusing" >&2
      exit 1
    fi
    echo "infra-apply: no state yet; planning with the lock" >&2
    scripts/infra-plan.sh "$dir" --lock >/dev/null
    ;;
  *)
    echo "infra-apply: unknown state '$2' (present or missing)" >&2
    exit 2
    ;;
esac

echo "infra-apply: apply" >&2
if ! tofu -chdir="$root" apply -input=false -no-color "$dir/prod.tfplan" >"$dir/apply.log"; then
  echo "infra-apply: apply failed" >&2
  exit 1
fi
grep -E '^Apply complete!' "$dir/apply.log" || echo "Apply complete."

# What dg-dns needs to write this app's custom domain records (ADR 0002): public by nature.
if entry=$(tofu -chdir="$root" output -json dg_dns 2>/dev/null); then
  printf '\nThe dg-dns entry for this app (it reads the CNAME target and the asuid value from these resources):\n\n'
  # shellcheck disable=SC2016  # the backticks are a Markdown code fence
  printf '```json\n%s\n```\n' "$(jq . <<<"$entry")"
fi
