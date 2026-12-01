#!/bin/sh
# The commit-msg hook (lefthook): a Conventional Commits header, and a warning
# when commit signing isn't enabled (main accepts only signed commits).
# Usage: scripts/check-commit-msg.sh <commit-message-file>
set -eu

types='build|chore|ci|docs|feat|fix|perf|refactor|revert|style|test'

# Ignore comment lines that git strips later.
header=$(grep -v '^#' "$1" | sed -n '1p' || true)

case $header in
  "fixup! "* | "squash! "* | "amend! "*)
    # Temporary messages, squashed away before they reach main.
    exit 0
    ;;
esac

status=0
if ! printf '%s\n' "$header" | grep -Eq "^($types)(\([a-z0-9._/-]+\))?!?: [^ ].*"; then
  cat >&2 <<EOF
error: the commit header is not a Conventional Commit:
  $header
Use '<type>[(scope)][!]: <summary>', with type one of:
  ${types}
Example: docs(adr): record the DNS decision
EOF
  status=1
fi

if [ "$(git config --bool commit.gpgSign 2>/dev/null || echo false)" != true ]; then
  echo "warning: commit.gpgSign is not enabled; main accepts only signed commits." >&2
fi

exit "$status"
