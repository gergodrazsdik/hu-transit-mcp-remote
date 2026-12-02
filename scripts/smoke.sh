#!/usr/bin/env bash
# Smoke tests against a running server.
# Usage: scripts/smoke.sh tools <base-url>
#          A server without sign-in (AUTH_DISABLED=true) and a dummy key: initialize,
#          tools/list (six tools), and find_stop reaching the real FUTÁR API, which refuses
#          the dummy key.
#        scripts/smoke.sh auth <base-url> <resource-url>
#          A server with sign-in: /healthz, the protected resource metadata at both paths,
#          and /mcp without a token answering 401 with the challenge Claude follows.
set -euo pipefail

mode=${1:?usage: smoke.sh tools|auth <base-url> [resource-url]}
base=${2:?missing base URL}
fail=0

ok() { printf 'ok    %s\n' "$1"; }
bad() { printf 'FAIL  %s\n' "$1" >&2; fail=1; }

# rpc <method> <params-json>: POST one JSON-RPC request to /mcp, print the response body.
rpc() {
  curl -fsS "$base/mcp" \
    -H 'Content-Type: application/json' \
    -H 'Accept: application/json, text/event-stream' \
    -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"$1\",\"params\":$2}"
}

case $mode in
  tools)
    init=$(rpc initialize '{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}')
    if [ "$(jq -r '.result.serverInfo.name' <<<"$init")" = hu-transit ]; then ok initialize; else bad "initialize: $init"; fi

    tools=$(rpc tools/list '{}' | jq -r '[.result.tools[].name] | sort | join(",")')
    if [ "$tools" = departures,find_stop,nearby_stops,plan_trip,service_alerts,train_connections ]; then
      ok "tools/list: $tools"
    else
      bad "tools/list: $tools"
    fi

    # The dummy key reaches FUTÁR and is refused there: the whole path works, and the
    # message is the server's own, without the key.
    text=$(rpc tools/call '{"name":"find_stop","arguments":{"query":"Deák"}}' | jq -r '.result.content[0].text')
    if [[ $text == *"BKK API"* && $text != *dummy* ]]; then
      ok "find_stop reached FUTÁR: $text"
    else
      bad "find_stop: $text"
    fi
    ;;
  auth)
    resource=${3:?missing resource URL}
    origin=${resource%"${resource#*://*/}"}
    origin=${origin%/}
    path=/${resource#*://*/}

    if [ "$(curl -fsS "$base/healthz")" = ok ]; then ok /healthz; else bad /healthz; fi

    for p in /.well-known/oauth-protected-resource "/.well-known/oauth-protected-resource$path"; do
      doc=$(curl -fsS "$base$p")
      if [ "$(jq -r .resource <<<"$doc")" = "$resource" ] &&
        jq -e '.authorization_servers[0] | test("^https://login.microsoftonline.com/.+/v2.0$")' <<<"$doc" >/dev/null &&
        jq -e '.scopes_supported | index("offline_access")' <<<"$doc" >/dev/null; then
        ok "metadata at $p"
      else
        bad "metadata at $p: $doc"
      fi
    done

    headers=$(curl -sS -o /dev/null -D - "$base/mcp" -H 'Content-Type: application/json' \
      -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}')
    status=$(head -1 <<<"$headers" | awk '{print $2}')
    challenge=$(grep -i '^www-authenticate:' <<<"$headers" | tr -d '\r' || true)
    want="resource_metadata=\"$origin/.well-known/oauth-protected-resource$path\""
    if [ "$status" = 401 ] && [[ $challenge == *"$want"* ]]; then
      ok "401 without a token: $challenge"
    else
      bad "no token: status $status, $challenge"
    fi
    ;;
  *)
    echo "unknown mode: $mode" >&2
    exit 2
    ;;
esac

exit "$fail"
