#!/usr/bin/env bash
# Applies the repository's merge settings and the rulesets in .github/rulesets/, or reads them back
# and reports differences. Adapted from Weesite's scripts/github-settings.sh.
#
# Usage: scripts/github-settings.sh [--check] <owner/repo>
#   --check  only read the settings and report differences (exit 1 if any)
#
# Needs gh (authenticated as a repository admin) and jq. Idempotent: run it again at any time.
set -euo pipefail

check_only=false
repo=
for arg in "$@"; do
  case $arg in
    --check) check_only=true ;;
    -*)
      echo "unknown option: $arg" >&2
      exit 2
      ;;
    *) repo=$arg ;;
  esac
done
if [[ ! $repo =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then
  echo "usage: $0 [--check] <owner/repo>" >&2
  exit 2
fi

root=$(cd "$(dirname "$0")/.." && pwd)
api="repos/$repo"
diffs=0

# Squash only: GitHub signs the squash commit, so main keeps signed commits and a linear history.
general='{
  "has_issues": false, "has_wiki": false, "has_projects": false,
  "allow_squash_merge": true, "allow_rebase_merge": false, "allow_merge_commit": false,
  "squash_merge_commit_title": "PR_TITLE", "squash_merge_commit_message": "PR_BODY",
  "allow_auto_merge": false, "allow_update_branch": true, "delete_branch_on_merge": true
}'

report() { # <name> <ok:true|false> <detail>
  if [[ $2 == true ]]; then
    printf '  ok    %s\n' "$1"
  else
    printf '  DIFF  %s: %s\n' "$1" "$3"
    diffs=$((diffs + 1))
  fi
}

put() { # <method> <path> <json>
  printf '%s' "$3" | gh api --method "$1" "$2" --input - --silent
}

ruleset_id() { # <name>
  gh api "$api/rulesets" --jq ".[] | select(.name == \"$1\") | .id"
}

# jq: is every key and value of $w present in $h (arrays compared element by element)?
# shellcheck disable=SC2016  # jq variables, not shell expansions
subset='def sub($w; $h):
  if ($w|type) == "object" then ($h|type) == "object" and all($w|keys[]; . as $k | sub($w[$k]; $h[$k]))
  elif ($w|type) == "array" then ($h|type) == "array" and ($w|length) == ($h|length)
    and all(range(0; $w|length); sub($w[.]; $h[.]))
  else $w == $h end;
def norm: .rules |= (sort_by(.type) | map(
  if .type == "required_status_checks" then .parameters.required_status_checks |= sort_by(.context) else . end));'

apply() {
  echo "Applying settings to $repo"
  echo "- merge settings"
  put PATCH "$api" "$general"
  echo "- rulesets"
  local file rs name id
  for file in "$root"/.github/rulesets/*.json; do
    rs=$(jq -c . "$file")
    name=$(jq -r .name <<<"$rs")
    id=$(ruleset_id "$name")
    if [[ -n $id ]]; then
      put PUT "$api/rulesets/$id" "$rs"
    else
      put POST "$api/rulesets" "$rs"
    fi
    echo "  $name"
  done
  echo
}

check() {
  echo "Checking settings of $repo"
  local have ok file want name id
  have=$(gh api "$api")
  ok=$(jq --argjson w "$general" "$subset sub(\$w; .)" <<<"$have")
  report "merge settings" "$ok" \
    "$(jq -c --argjson w "$general" '. as $h | $w | with_entries(select(.value != $h[.key])) | keys' <<<"$have")"
  for file in "$root"/.github/rulesets/*.json; do
    want=$(jq -c . "$file")
    name=$(jq -r .name <<<"$want")
    id=$(ruleset_id "$name")
    if [[ -z $id ]]; then
      report "ruleset $name" false "missing"
      continue
    fi
    ok=$(jq -n --argjson w "$want" --argjson h "$(gh api "$api/rulesets/$id")" \
      "$subset (\$w | norm) as \$w | (\$h | norm) as \$h | sub(\$w | del(.name); \$h)")
    report "ruleset $name" "$ok" "differs from $(basename "$file")"
  done
  if [[ $diffs -eq 0 ]]; then
    echo "All settings match."
  else
    echo "$diffs setting(s) differ."
    return 1
  fi
}

if [[ $check_only == false ]]; then
  apply
fi
check
