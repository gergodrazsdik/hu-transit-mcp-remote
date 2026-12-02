# 0001: Our own server, in Go, instead of the pinned upstream

- Status: accepted (maintainer, 2026-11-30)
- Date: 2026-11-30
- Supersedes: the brief's "Upstream" decision, "Container and entry point", the upstream parts of
  "CI/CD and supply chain" and of phase 2

## Context and problem statement

The brief wrapped [kukshaus/hu-transit-mcp](https://github.com/kukshaus/hu-transit-mcp) at a
pinned, reviewed commit: our HTTP entry point imports upstream's FastMCP object, and every upstream
change goes through a review in `sbx`, a `REVIEW.md` entry and a weekly `upstream-watch` workflow.

Upstream is small: about 600 lines in two files (`server.py` with five tools, `client.py` over four
FUTÁR endpoints) and 170 lines of parsing tests, written quickly. Wrapping it costs more than the
code is worth:

- The review machinery is most of the supply-chain work in the brief, for 600 lines.
- We can't change tool descriptions, and they matter: claude.ai drops the server's `instructions`
  (anthropics/claude-ai-mcp#93), so the tool descriptions are what claude.ai's model sees.
- `train_connections` fetches station boards one at a time: Budapest to Miskolc is about 33
  sequential FUTÁR calls (four Budapest terminals × six departure windows, plus nine arrival
  windows), more when a busy board is split. That's slow and spends the BKK key's quota.
- There is no caching, and auth, rate limits and dependencies follow upstream's choices.
- Cold start counts: Claude gives discovery requests 10 seconds, and the first request after idle
  pays for the image pull and process start. Python with FastMCP 4.1.6 is a venv of roughly
  150–200 MB (pydantic, starlette, authlib, cryptography, …) and an estimated 1–3 seconds of
  imports on 0.25 vCPU (not measured).

## Considered options

1. **Keep upstream pinned** (the brief): least code of our own, all the costs above.
2. **Fork into this repository, in Python:** keeps FastMCP's built-in auth (`RemoteAuthProvider`
   with `AzureJWTVerifier`), rate limiting and skills extension; keeps the image size and start time.
3. **Rewrite in Go** with the official [go-sdk](https://github.com/modelcontextprotocol/go-sdk):
   v1.9.0 (2026-11-17) has `auth.RequireBearerToken` (bearer check, scopes, `401` with
   `WWW-Authenticate`) and `auth.ProtectedResourceMetadataHandler` (RFC 9728). A static binary of
   about 15 MB on a distroless base, starting in tens of milliseconds.
4. **Rewrite in C# with Native AOT:** the maintainer's main stack, official SDK 2.4.0 (stable);
   fast start with AOT, but the SDK's AOT and trimming support wasn't confirmed.

## Decision outcome

Chosen option: 3, a Go rewrite, as the maintainer chose (2026-11-30).

| Part | Decision |
| --- | --- |
| Tools | The same five tools with the same names and parameters (`find_stop`, `departures`, `plan_trip`, `train_connections`, `service_alerts`), so the skill and the local box stay interchangeable. Descriptions rewritten for claude.ai, carrying what the server instructions said (Hungarian stop names, Budapest local time) |
| FUTÁR client | Ported from upstream's `client.py`, keeping its findings: the board start is `time` in Unix seconds (not `startTime`), boards return at most 200 rows (split the window when `limitExceeded`), "Budapest" means its four rail terminals, the key never appears in errors (the API echoes it in URLs and bodies) |
| Improvements | `train_connections` fetches boards concurrently with a small bound; a short in-memory cache for stop searches and alerts; per-call timeouts |
| MCP | go-sdk, Streamable HTTP at `/mcp`, stateless, JSON responses if Claude's clients accept them. **Verify** the option names in the pinned SDK version |
| Auth | `auth.RequireBearerToken` with our verifier: Entra JWKS, issuer, audience (client ID, v2 tokens), `scp` containing `mcp.access`, `tid` and `oid` matching. JWT library chosen at implementation (golang-jwt with keyfunc, or jwx), fewest dependencies wins. Metadata at `/.well-known/oauth-protected-resource` and `/.well-known/oauth-protected-resource/mcp`. **Verify** the exact `WWW-Authenticate` value the SDK sends |
| Rate limits | `golang.org/x/time/rate`: a bucket per `oid` and a global one, plus a daily cap; an HTTP `429` before the MCP handler runs |
| Health | `/healthz`, unauthenticated, no FUTÁR call |
| Time zone | `Europe/Budapest` from the embedded `time/tzdata`, so the image needs no zoneinfo |
| Image | Multi-stage `Containerfile`: Go build stage and `gcr.io/distroless/static` `nonroot`, both by digest; `CGO_ENABLED=0`, `-trimpath`; `EXPOSE 8080`. Dependabot keeps the base digests current (its docker ecosystem reads `Containerfile`) |
| Tooling | Go from dnf (1.27), `GOTOOLCHAIN=local`; `go vet`, staticcheck and govulncheck pinned with `go.mod`'s `tool` directive, so nothing is installed machine-wide; `gofmt`; Dependabot for Go modules |
| Tests | The upstream parsing tests ported to Go table tests with recorded (scrubbed) FUTÁR responses; auth tests against a local JWKS; rate limit; metadata documents; `just smoke` against the image |
| Credit | `NOTICE` keeps upstream's MIT copyright and licence text; the ported files say they're ported from hu-transit-mcp. The README already credits upstream |
| Upstream | Not built, pinned or watched by a workflow. Its repository is read now and then for new tools worth porting (reading needs no `sbx`; running or building it still does) |

### Consequences

- Gone from the brief: `UPSTREAM_SHA`, `REVIEW.md`, the `sha`, `upstream-diff`, `bump` and
  `bump-bases` recipes, the `upstream-watch` workflow, and with it the question of how it reports
  now that issues are off.
- We own the FUTÁR client: an API change breaks us, not upstream. `just smoke` with the real key
  (maintainer only) and the parsing tests catch most of it.
- The repository is MIT-0, but the files ported from upstream carry upstream's MIT terms
  (`NOTICE`).
- FastMCP's skills extension goes with Python; the skill stays in the plugin
  ([ADR 0004](0004-plugin-and-skill.md)).
- [hu-transit-mcp-box](https://github.com/gergodrazsdik/hu-transit-mcp-box) stays as it is for
  Claude Desktop and Claude Code (maintainer, 2026-11-30). Once the remote server is done, decide
  whether this repository also gets a local install (the same binary over stdio, in a hardened
  container) and the box is archived.
- Cold start target: container start to ready in well under a second; measure the whole wake-up
  (activation, pull, start) from Claude against the 10-second limit.

## Amendment (2026-12-02): as built in phase 2

What the implementation settled, where the table above left it open or differs:

- **Versions:** go-sdk v1.9.0, golang-jwt v5.3.1 (v5.4.0 was two days old: the 7-day cooldown),
  `golang.org/x/time` and `x/sync`. staticcheck and govulncheck live in `tools/go.mod`
  (`go tool -modfile=tools/go.mod …`), so they aren't dependencies of the server.
- **MCP options:** `mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}`; a stateless
  server answers `tools/call` without an `initialize` first.
- **Auth:** golang-jwt with our own small JWKS fetch (`internal/entra`), no JWKS library. The SDK's
  `RequireBearerToken` sends `Bearer resource_metadata="<origin>/.well-known/oauth-protected-resource/mcp",
  scope="<App ID URI>/mcp.access"`. Entra's `scp` has the short scope, so the verifier returns it in
  full form for the middleware's check; the challenge then names the scope as Entra expects it
  requested. `ALLOWED_OIDS` is required: no list, no start.
- **Rate limits:** per tool call inside the handlers, not as HTTP `429` (`initialize` and
  `tools/list` don't spend the BKK quota): per user, global and per Budapest day, refused as a tool
  error that says when to retry. Besides that, the FUTÁR client caps itself at 10 requests a
  second, `/mcp` serves at most 16 requests at once (`503` beyond), and the SDK's 413 body limit
  applies.
- **Local runs:** `AUTH_DISABLED=true` turns sign-in off and is refused when `CONTAINER_APP_NAME`
  is set (Container Apps sets it in every replica); `just run` and `just smoke` publish the port on
  `127.0.0.1` only. A `-stdio` flag serves the same tools over stdio, without sign-in.
- **Output:** each tool returns structured content with an output schema; `find_stop` wraps its
  list in `{count, stops}`. A plan's merged walks now add their metres (upstream kept the first).
- **Image:** 13.8 MB, UID 65532, `LICENSE` and `NOTICE` under `/licenses`; container start to a
  healthy `/healthz` in about 0.4 s locally, `podman run` included (`just startup`).

## Amendment (2026-12-02): a sixth tool

`nearby_stops` lists the stops and stations near a position (FUTÁR's `stops-for-location`),
nearest first, with platforms merged into their station. It's for "the next tram near me": the
mobile apps can give Claude the user's position, but the five upstream tools only take names. The
other five keep upstream's names and parameters, so the skill still works with the local server;
it says what to do there when `nearby_stops` is missing.

## Amendment (2026-12-02): the box is archived

hu-transit-mcp-box is archived (maintainer). Claude Code works with the remote server through the
plugin's connector, from Anthropic's addresses like the other clients, so no client needs a local
server and this repository gets no local install.
