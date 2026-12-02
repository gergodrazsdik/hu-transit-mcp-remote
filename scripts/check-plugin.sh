#!/usr/bin/env bash
# Checks the marketplace and its plugins without Claude Code (CI has none; locally `just
# lint-plugin` also runs `claude plugin validate`). Fails on:
# - a marketplace without name, owner or plugins, or an entry whose source is missing, leaves the
#   repository, or whose name differs from its plugin.json
# - a plugin.json without name, version (x.y.z), description or license
# - an .mcp.json server that isn't a remote https server, or that sends headers (no secrets in a
#   plugin: everyone who installs it gets its files)
# - a skill whose frontmatter name differs from its folder or has no description
# - a README under 40 words (outside code blocks), or a top-level bin/ (claude.ai refuses it)
# Usage: scripts/check-plugin.sh
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
errors=0
fail() {
  echo "error: $*" >&2
  errors=$((errors + 1))
}

market=.claude-plugin/marketplace.json
jq -e '(.name | type == "string") and (.owner.name | type == "string") and (.plugins | type == "array" and length > 0)' \
  "$market" >/dev/null || fail "$market: needs name, owner.name and a non-empty plugins list"

while IFS=$'\t' read -r name source; do
  case $source in
    ./*) ;;
    *)
      fail "$market: $name: source must be a ./ path in this repository"
      continue
      ;;
  esac
  if [[ $source == *..* ]] || [[ ! -d $source ]]; then
    fail "$market: $name: source $source is not a directory in this repository"
    continue
  fi
  manifest=$source/.claude-plugin/plugin.json
  [[ -f $manifest ]] || {
    fail "$manifest: missing"
    continue
  }
  jq -e --arg n "$name" '.name == $n' "$manifest" >/dev/null || fail "$manifest: name isn't \"$name\""
  jq -e '(.version | type == "string" and test("^[0-9]+\\.[0-9]+\\.[0-9]+$")) and (.description | type == "string" and length > 0) and (.license | type == "string")' \
    "$manifest" >/dev/null || fail "$manifest: needs version (x.y.z), description and license"

  if [[ -f $source/.mcp.json ]]; then
    jq -e '.mcpServers | type == "object" and length > 0 and all(.[];
        .type == "http" and (.url | type == "string" and startswith("https://")) and (has("headers") | not))' \
      "$source/.mcp.json" >/dev/null ||
      fail "$source/.mcp.json: servers must be type http with an https url and no headers"
  fi

  [[ -e $source/bin ]] && fail "$source/bin: claude.ai and Cowork refuse a plugin with a top-level bin/"

  for skill in "$source"/skills/*/SKILL.md; do
    [[ -e $skill ]] || continue
    dir=$(basename "$(dirname "$skill")")
    front=$(awk 'NR == 1 && $0 == "---" { inside = 1; next } inside && $0 == "---" { exit } inside' "$skill")
    grep -qx "name: $dir" <<<"$front" || fail "$skill: frontmatter name isn't \"$dir\""
    grep -qE '^description: .{20,}' <<<"$front" || fail "$skill: frontmatter needs a description"
  done

  readme=$source/README.md
  if [[ -f $readme ]]; then
    words=$(awk '/^```/ { code = !code; next } !code' "$readme" | wc -w)
    ((words >= 40)) || fail "$readme: $words words outside code blocks, needs at least 40"
  else
    fail "$readme: missing"
  fi
  echo "plugin $name: checked"
done < <(jq -r '.plugins[] | [.name, (.source | if type == "string" then . else "" end)] | @tsv' "$market")

if ((errors > 0)); then
  echo "$errors problem(s)" >&2
  exit 1
fi
