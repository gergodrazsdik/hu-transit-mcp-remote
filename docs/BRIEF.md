# Brief: hu-transit-mcp-remote

Written 2026-11-30, before any code. It records what was decided, what was found while gathering
the details, and the order to build in. Items marked **Verify** are assumptions to check early;
the design changes if one fails.

## Status (2026-11-30, after the first planning session)

The shared DNS repository (dg-dns) is live since 2026-12-01, so implementation can start. The
maintainer confirmed on 2026-12-01: owner-only Entra sign-in and scale to zero stay (serving the
public was costed and dropped: request charges aren't capped by the replica limit). The
[ADRs](adr/README.md) change parts of this brief and win where they differ:

- [ADR 0001](adr/0001-own-server-in-go.md): our own server in Go, ported from upstream, replaces
  the pinned upstream build. Everything below about `UPSTREAM_SHA`, `REVIEW.md`, FastMCP, the
  Python entry point, `upstream-diff`/`bump`/`bump-bases` and `upstream-watch` is superseded.
- [ADR 0002](adr/0002-dns-in-the-dns-repository.md): the records go in a separate DNS repository,
  not in Weesite's `PROD_DNS_RECORDS`.
- [ADR 0003](adr/0003-certificate-and-allowlist.md): DigiCert's validation addresses join the
  allowlist, or the managed certificate can't be issued or renewed.
- [ADR 0004](adr/0004-plugin-and-skill.md): the plugin stays; skills over MCP don't replace it yet.

Other results from that session:

- GitHub issues are off (wiki and projects already were). Nothing needs them any more.
- BKK key: no separate key for now (maintainer). `just bkk-key` stores the existing one
  (`pass` entry `bkk/futar-api-key`, the box's) in Key Vault; a separate key can replace it later
  with the same recipe.
- Testing from this machine (Claude Code, `curl`): a maintainer-only recipe adds the current public
  IP as a named allow rule (`az containerapp ingress access-restriction set`) and another removes
  it. The rule is drift while it exists; the next `infra-apply` removes it too. Claude Code isn't
  a main use case, so nothing else changes for it.
- Entra: `gergodrazsdik.com` is a verified domain in the subscription's tenant (maintainer), so
  `https://hu-transit.mcp.gergodrazsdik.com/mcp` is a valid Application ID URI. That **Verify**
  item and the `MS=` TXT record are gone.
- Container Apps: the cool-down is `cooldown_period_in_seconds` in `azurerm_container_app`'s
  `template` (azurerm 4.54.0 and later, at least 1, default 300). It applies only to scaling from
  the last replica to zero; `polling_interval_in_seconds` doesn't apply to HTTP scale rules.
- Dependabot's docker ecosystem reads `Containerfile` (dependabot-core #11141), so it can keep the
  base image digests current.
- Claude's docs list Entra among providers that serve only `/.well-known/openid-configuration`, and
  say the metadata should advertise `code_challenge_methods_supported`. Answered in phase 6 below:
  Claude accepts Entra's metadata as it is.
- Verified 2026-12-02 (phase 4): requests the IP allowlist refuses don't wake a scaled-to-zero
  app (it scaled to zero 97 s into the check, then 48 refused requests over two minutes left it at 0
  replicas for the next three minutes); refusals take 0.1-0.4 s. `polandcentral` had room for the
  environment.
- Verified 2026-12-02 (phase 5): with DigiCert's addresses in the allowlist, the managed
  certificate for `hu-transit.mcp.gergodrazsdik.com` was issued (GeoTrust TLS RSA CA G1, six
  months) and bound in the same apply. The managed certificate resource has no expiry date in the
  API, so the drift check reads it from the served certificate instead.
- Verified 2026-12-02 (phase 6): a custom connector in claude.ai with the app registration's client
  ID and no secret signs in through Entra (public client, PKCE, Entra's own metadata, no shim) and
  calls the tools. A cold start takes about 20 s from the first request (image pull 3 s, then about
  11 s before the container is created, then the probes), over the 10 s Claude gives discovery.
  Both Connects started from zero: the first never fetched the protected resource metadata and
  sent the browser to `/authorize` on our origin; the second fetched it and signed in. Whether
  the cold start caused the first failure, and whether tool calls survive one, is open.
  Claude also holds a `subscriptions/listen` request open while the server advertises
  list-changed notifications, which keeps the replica awake; the server no longer advertises them.
- Verified 2026-12-02 (phase 6, later): without the list-changed capability Claude opens no listen
  request, and the app scales to zero after the cool-down. A tool call that wakes the app fails:
  the container was up 16 s after the trigger, ready about 20 s after, and the chat had already
  given up; its own reconnect a minute later worked. So the app keeps one replica during the day
  (`warm_hours`, 07:00-23:00 Budapest time, KEDA cron rule) and scales to zero at night.
- Verified 2026-12-02 (phase 6, cold start test): four throwaway apps in the same environment, each
  woken from zero three times: with the identity and the Key Vault reference (as prod), with the
  identity and a plain secret, with neither, and with neither plus a readiness probe every second.
  `/healthz` answered after 11-27 s. The wait between the image pull and the container start
  varied from one start to the next, also without the identity and the Key Vault reference (with
  both: 11, 11 s; identity only: 12, 12, 7 s; neither: 12, 3, 3 s and 13, 12 s), so it's Azure's.
  A readiness probe every second saves about 3 s, which doesn't get a cold start under Claude's
  limit, so the probes stay and the warm hours are the fix.
- 2026-12-02, after phase 6: `main` is protected from here on (ruleset in `.github/rulesets/`,
  `just github-settings`): pull requests only, squash merges, signed commits, the four checks
  required. Squash because GitHub signs the squash commit.
- Phase 8 (2026-12-02): a weekly `drift` workflow (the plan with the plan identity, which trusts
  `main`, and the certificate's expiry read from the served certificate), a request alert (over
  300 requests an hour, mailed to the subscription's Owners through a role receiver, so no address
  in the code), a kill switch (`just disable` deactivates the revisions, `just enable` activates
  the latest) and the README with setup, costs and operations. The rate limits stay at 30 a minute
  per user, 60 in all and 500 a day. The upstream watch is dropped (maintainer): since the Go
  rewrite there's no pinned upstream code to compare.
- Verified 2026-12-02 (phase 8): the first `drift` run passed (no drift, certificate fine). The kill
  switch works: after `just disable` the only revision was inactive and stopped with 0 replicas,
  the domain and the 14 allowlist rules stayed, and every request got `404` (before the
  allowlist's `403`); `just enable` brought the same revision back.
- Verified 2026-12-02 (phase 7): a plugin's bundled connector takes our own OAuth client: claude.ai
  asked to connect it on install, recognised that it needs sign-in, and offered the custom OAuth
  option with a client ID field (`just client-id` prints it). So the plugin replaces the custom
  connector; the maintainer removed the custom connector and the local server in claude.ai first.
  The skill and connector work on the web and on mobile. On mobile, with no starting point given,
  Claude took one from memory rather than the device's location; the skill now says to use a
  location tool when there is one, and otherwise to ask.
- Seen 2026-12-02 (plugin 0.2.0, the first update): Claude Desktop's automatic sync hadn't picked
  up the new version after a few minutes; **Check for updates** found it, **Update** installed it,
  and the connector's tools needed a manual refresh to show `nearby_stops`. The plugin's README
  says so.
- Verified 2026-12-02 (after phase 7): `nearby_stops` works against the live API, on mobile too
  (position from the device, nearest stop, then its departures), and Claude in Chrome uses the
  plugin's connector. That closes the verify list.
- 2026-12-02: hu-transit-mcp-box is archived (maintainer). Claude Code uses the remote server too,
  through the plugin's connector, with no allowlist rule for this machine: the account's connector
  reaches the server from Anthropic's addresses. So Claude Desktop, claude.ai, mobile, Claude in
  Chrome and Claude Code all use this server, and `just allow-my-ip` is only for `curl` tests.

## Goal

Use the hu-transit MCP tools from Claude where a local stdio server can't run: claude.ai on the web,
the mobile apps, Claude in Chrome, and the desktop app's connectors. These clients connect only to
remote MCP servers, and they connect from Anthropic's cloud, not from the user's device.

The existing [hu-transit-mcp-box](https://github.com/gergodrazsdik/hu-transit-mcp-box) project
(private, `~/projects/hu-transit-mcp-box`) runs the same upstream server over stdio in a hardened
local podman container, for Claude Code and Claude Desktop on this machine. It stays as it is.

Targets, in order of priority:

1. Lowest running cost: scale to zero, nothing billed while idle beyond cents.
2. Only the owner can use it: OAuth sign-in, and traffic accepted only from Anthropic's egress
   range.
3. A flood can't run up the bill or burn the BKK API key's quota.
4. Easy to add to Claude: one plugin (connector and skill) from this repository.

Non-goals: serving other people, high availability, a staging environment, changing the upstream
server's tools.

## Decisions

| Topic | Decision |
| --- | --- |
| Repository | `gergodrazsdik/hu-transit-mcp-remote`, public, MIT-0, contributions not accepted, credit to upstream |
| Upstream | [kukshaus/hu-transit-mcp](https://github.com/kukshaus/hu-transit-mcp) at a pinned, reviewed commit, built from its own `uv.lock`; same review process as hu-transit-mcp-box |
| Hosting | Azure Container Apps, consumption plan, one app, 0 to 1 replicas, smallest size |
| Environments | One: `prod` |
| Infrastructure | OpenTofu, `infra/bootstrap` and `infra/app`, adapted from weesite |
| Secrets | BKK API key in the app's Key Vault, read by the Container App through a Key Vault reference |
| Address | `https://hu-transit.mcp.gergodrazsdik.com/mcp` |
| Sign-in | Entra ID OAuth: an app registration in the owner's tenant is the authorization server; the server validates Entra access tokens itself |
| Network | Ingress allows only Anthropic's published outbound ranges. Claude Code keeps using the local hu-transit-mcp-box |
| Images | GHCR, public package, deployed by digest (as weesite) |
| Claude integration | A plugin in this repo (marketplace): remote MCP server entry plus a usage skill |

## What was found

### Upstream

- Pinned and reviewed in hu-transit-mcp-box at `c28fdcbc6c335a3c621ce1bb5b3ce07df43b1e54`
  (2026-11-30, see that repo's `REVIEW.md`). Start from the same commit and copy its review entry.
- `server.py` builds a module-level `mcp = FastMCP(...)` and `main()` calls `mcp.run()`, which is
  stdio. There's no option for HTTP transport.
- The upstream `uv.lock` already has the full `fastmcp` 4.1.6 with its server extras: `uvicorn`,
  `starlette`, `authlib`, `pyjwt`, `cryptography`, `py-key-value-aio` (memory and filetree stores).
  So an HTTP entry point with token validation needs **no new dependencies**: the image keeps
  installing exactly upstream's lock.
- The API key is read from `BKK_API_KEY`. There's a macOS Keychain fallback that only runs when a
  `security` binary exists, which the image doesn't have.
- Licence: MIT, `Copyright (c) 2026 Sergej Kukshausen`. The published image contains upstream code,
  so it must carry that notice.

### Claude's remote connectors

From [Add a connector that isn't in the directory](https://claude.com/docs/connectors/custom/remote-mcp)
and [Authentication for connectors](https://claude.com/docs/connectors/building/authentication.md):

- Authentication options: OAuth (DCR, CIMD, or "Use your own OAuth client" with a client ID and an
  optional secret), no authentication, or **request headers** (a static API key). Request headers
  are a beta for "a limited set of organizations", so a personal plan can't rely on them. The docs
  also say never to accept a credential in the URL.
- claude.ai web, Desktop, mobile and Cowork share one redirect URI:
  `https://claude.ai/api/mcp/auth_callback`. Claude Code uses its own CIMD and a loopback redirect.
- Discovery: an unauthenticated request must get a `401` with
  `WWW-Authenticate: Bearer resource_metadata="…"` pointing at RFC 9728 protected resource metadata.
  Its `resource` must equal the URL entered in Claude exactly, and only the first entry of
  `authorization_servers` is used. The authorization server's metadata (RFC 8414 or OIDC discovery)
  must be reachable from Anthropic's egress range.
- Claude sends PKCE (S256) and an RFC 8707 `resource` parameter. With Entra ID, the MCP URL must be
  an Application ID URI on the app registration, or the token request fails with `AADSTS9010010`.
- Claude asks for `offline_access` (a refresh token) when the authorization server lists it, and
  refreshes on `401` and shortly before expiry.
- Discovery, registration and token endpoints get 10 seconds to answer. Scale to zero means a cold
  start on the first request: measure it, it must stay well under that.
- **Anthropic's outbound IPs** for MCP calls: `160.79.104.0/21` and `153.61.208.0/20`
  ([IP addresses](https://platform.claude.com/docs/en/api/ip-addresses)). Older single addresses
  (`34.162.x.x`) are phased out.
- A GitHub issue reported the OAuth flow hanging on mobile
  ([anthropics/claude-ai-mcp#112](https://github.com/anthropics/claude-ai-mcp/issues/112)).
  Connect on the web first; the connector then reaches the mobile apps through the account.

### Plugins

From [Plugin feature support](https://claude.com/docs/plugins/platform-support.md) and
[Plugin structure](https://claude.com/docs/plugins/build.md):

- One plugin folder works in chat (web, desktop, mobile), Cowork and Claude Code. Skills load
  everywhere. A remote `http` server in `.mcp.json` shows on the plugin's **Connectors** tab in chat
  and Cowork, where the user connects it; Claude Code connects to it directly.
- Install paths: **Customize > Plugins > Add marketplace** with the GitHub repo URL, or upload a zip.
  In Claude Code, `/plugin marketplace add gergodrazsdik/hu-transit-mcp-remote`. A plugin installed
  on the account also syncs into Claude Code.
- No secrets in `.mcp.json`. A top-level `bin/` directory makes claude.ai refuse the plugin.
- `claude plugin validate <dir>` checks the manifest.

### weesite (what to copy)

`~/projects/weesite/infra` has `bootstrap/` (state storage, state encryption keys, GitHub OIDC
identities, GitHub environments and secrets, budgets, provider registration) and `app/` (one state
per environment). The relevant patterns, with files to read:

- State: azurerm backend with Entra ID auth, OpenTofu client-side encryption with an `azure_vault`
  key per state, first run with a local override then `bootstrap-migrate`
  (`bootstrap/backend.tf`, `state.tf`, `README.md`, the `bootstrap-*` recipes in the `justfile`).
- Identities: user-assigned managed identities with federated credentials using GitHub's immutable
  subject format; a read-only plan identity behind a `plan` environment with a reviewer; an apply
  identity per environment (`bootstrap/identities.tf`, `github.tf`).
- Container App: Key Vault references through a user-assigned identity, image ignored by OpenTofu
  and deployed by digest (`app/containerapp.tf`, `scripts/deploy-app.sh`).
- Custom domain: hostname, free managed certificate, binding through `azapi`
  (`app/domain.tf`; azurerm can't bind managed certificates).
- App registration with azuread, owned by the apply identity, which needs Graph
  `Application.ReadWrite.OwnedBy` granted by the bootstrap (`app/signin.tf`, `bootstrap/signin.tf`).
- Workflows: `infra-static`, `infra-plan`, `infra-apply`, `app`, `drift`, `lint`
  (`.github/workflows/`, `scripts/infra-plan.sh`, `plan-summary.sh`, `infra-apply.sh`).
- Static checks: `tofu fmt`/`validate`, TFLint (`.tflint.hcl`), Checkov (`.checkov.yaml`), conftest
  policy (`policy/`), with inline waivers.

Leave out: test environment, ops identities, the state audit workspace, Application Insights,
storage, the re-index job, availability tests, sign-in secrets rotation, seed/geoip/load-test.

### DNS

The `gergodrazsdik.com` zone belongs to weesite's prod state (`rg-weesite-prod`,
`infra/app/dns.tf`). Extra records come from weesite's repository variable `PROD_DNS_RECORDS`
(JSON: `txt` name to list of values, `cname` name to target, `mx`). Both record types needed here
are supported, so **no change to weesite's code** is needed, only to that variable.

## Architecture

```text
claude.ai / mobile / Chrome / Desktop
        │  (Anthropic cloud, 160.79.104.0/21, 153.61.208.0/20)
        ▼
hu-transit.mcp.gergodrazsdik.com  ── CNAME (weesite's zone) ──▶ Container Apps ingress
        │                                     IP allowlist: Anthropic ranges only
        ▼
ca-…  (0–1 replica, 0.25 vCPU / 0.5 GiB)
  remote entry point (this repo)  ── /.well-known/oauth-protected-resource
     ├─ Entra token check (JWKS, iss, aud, scope, owner's oid)
     ├─ rate limit
     └─ upstream FastMCP app (tools) ──▶ futar.bkk.hu (BKK_API_KEY from Key Vault)

Browser sign-in: user ──▶ login.microsoftonline.com ──▶ claude.ai/api/mcp/auth_callback
(the user's browser never calls the Container App, so the IP allowlist doesn't block sign-in)
```

## Container and entry point

Copy from hu-transit-mcp-box: `Containerfile` (pinned `UPSTREAM_SHA`, base images by digest,
`uv sync --frozen --no-dev --no-editable`, UID 65532), `REVIEW.md`, and the recipes `sha`, `build`,
`scan`, `upstream-diff`, `bump`, `bump-bases`. Changes:

- Add `src/hu_transit_remote/` (this repo's own code, MIT-0): the HTTP entry point. Copy it into
  the runtime image and run it with the upstream venv's Python. It imports upstream's `mcp` object,
  so upstream code stays untouched.
- Copy upstream's `LICENSE` into the image (for example `/licenses/hu-transit-mcp.LICENSE`) and
  set OCI labels: `source` for this repo, plus the upstream URL and commit.
- `EXPOSE 8080`, no `--init` concerns (Container Apps sends SIGTERM to the process; check uvicorn
  shuts down cleanly as PID 1).
- `.dockerignore` so only the entry point and licence files reach the build context.

Entry point design:

- Build the ASGI app from upstream's server with FastMCP's HTTP app factory, Streamable HTTP at
  `/mcp`, **stateless** mode (and JSON responses if the clients accept them), so a cold start or a
  replica restart never strands a session ID. **Verify** the exact 4.1.6 API names
  (`http_app`, `stateless_http`) in the pinned source.
- Authentication, in order of preference: FastMCP's own remote-auth provider with its JWT verifier
  (JWKS URL, issuer, audience, required scope), if 4.1.6 has it and it serves the RFC 9728 metadata
  and the `401` with `resource_metadata`; otherwise a small Starlette middleware with `pyjwt`'s
  `PyJWKClient`. Either way also check that `oid` (and `tid`) match the owner, as a second gate
  after Entra's user assignment.
- Serve `/.well-known/oauth-protected-resource` and `/.well-known/oauth-protected-resource/mcp`
  without authentication. `resource` = `https://hu-transit.mcp.gergodrazsdik.com/mcp`, configured
  by environment variable, never hard-coded.
- Unauthenticated `/healthz` for the probes (no upstream call, no BKK key use).
- Rate limit before the tools run: a token bucket per `oid` and a global one (for example 30 tool
  calls a minute, 500 a day), plus uvicorn's concurrency limit. FastMCP's rate-limiting middleware
  if 4.1.6 has one, otherwise a few lines of our own. In-memory is enough with one replica.
- Never log tokens, the `Authorization` header or the BKK key. Upstream already keeps the key out
  of its error messages.
- Configuration from the environment only: `BKK_API_KEY`, `MCP_RESOURCE_URL`, `ENTRA_TENANT_ID`,
  `ENTRA_CLIENT_ID`, `ENTRA_REQUIRED_SCOPE`, `ALLOWED_OIDS`, rate limits, `PORT`.

Local checks (recipes): `just run` starts the image on localhost with a dummy key and auth turned
off by an explicit dev flag that the image refuses unless bound to `127.0.0.1`; `just smoke` sends
`initialize`, `tools/list` and a `find_stop` call over HTTP and expects the tool list and the
upstream's 401/403 message from the BKK API (as the box's smoke test does); `just smoke-auth`
checks that `/mcp` without a token answers `401` with the right `WWW-Authenticate`, and that the
metadata document is correct. Lint: `ruff`, `pyright` against an env with the same lock, hadolint.
Tests for the entry point with `pytest` (token checks with a local JWKS, rate limit, metadata).

## Sign-in with Entra ID

Entra ID has neither Dynamic Client Registration nor CIMD, so claude.ai uses **"Use your own OAuth
client"** with the app registration's client ID.

App registration (in `infra/app`, azuread provider, owned by the apply identity as in weesite):

- Single tenant (`AzureADMyOrg`), in the owner's tenant. Its service principal has
  `app_role_assignment_required = true`, and only the owner is assigned (object ID from a GitHub
  secret), so nobody else in the tenant can get a token.
- Application ID URI: `https://hu-transit.mcp.gergodrazsdik.com/mcp` (Claude's `resource` value).
  **Verify** whether Entra requires `gergodrazsdik.com` to be a verified custom domain of the tenant
  for an `https` Application ID URI. If it does, verify it (a `MS=…` TXT record on `@`, added to
  weesite's `PROD_DNS_RECORDS`; keep the existing `@` TXT values in that list).
- One delegated scope, `mcp.access`. Access token version 2. The PRM's `scopes_supported` lists
  the full scope (`<Application ID URI>/mcp.access`) and `offline_access`.
- Redirect URI `https://claude.ai/api/mcp/auth_callback`. Prefer a **public client** (redirect on
  the mobile-and-desktop platform, PKCE, no secret): nothing to rotate or store in claude.ai.
  **Verify** that Entra redeems the code without a secret for that redirect. Fallback: a
  confidential client (web platform) with a secret written to Key Vault by OpenTofu, valid for up
  to two years. claude.ai can't edit a connector's credentials, so rotation means removing and
  re-adding the connector.

Token checks in the server: signature against
`https://login.microsoftonline.com/<tenant>/discovery/v2.0/keys`, issuer
`https://login.microsoftonline.com/<tenant>/v2.0`, audience the client ID (v2 tokens), `scp`
containing `mcp.access`, `tid` and `oid` matching.

**Verify (biggest risk): Entra's metadata.** Claude reads the authorization server's discovery
document. Entra serves OIDC discovery at `/<tenant>/v2.0/.well-known/openid-configuration`, but
not RFC 8414's path, and its metadata doesn't list `code_challenge_methods_supported`. If Claude
rejects it, serve our own authorization server metadata from the app (issuer = our origin,
`authorization_endpoint` and `token_endpoint` pointing at Entra, `code_challenge_methods_supported:
["S256"]`) and list our origin first in `authorization_servers`. Claude's backend fetches it from
the allowed range, and the user's browser still goes straight to Entra, so the allowlist holds.

Fallback if Entra can't be made to work: FastMCP's OAuth proxy (DCR and CIMD in front of GitHub or
Entra). The user's browser then calls our `/authorize` and callback, so the IP allowlist has to go,
and token state needs persistent storage to survive scale-to-zero (an Azure Files share or a
storage table). Decide that only after the spike.

## Flood and cost protection

Layers, cheapest first:

1. **IP allowlist on the ingress**: allow `160.79.104.0/21` and `153.61.208.0/20` only (a variable,
   so the list can be updated when Anthropic changes it). Everything else gets a 403 from the
   Container Apps ingress. **Verify** that a denied request doesn't start a replica when the app is
   at zero (scale to zero, send requests from home for a few minutes, check the replica count and
   the billing metrics).
2. **Authentication** before any tool runs: requests without a valid token cost a few milliseconds
   and never touch the BKK API.
3. **Rate limits** in the app (per user and global), which protect the BKK key's quota.
4. **Hard ceiling on spend**: `max_replicas = 1`, 0.25 vCPU and 0.5 GiB. Even a replica kept busy all
   month costs at most about **$20** (see below). A shorter cool-down than the default 300 s
   (for example 120 s) cuts the idle tail after each use; **Verify** azurerm's attribute for it.
5. **Budget** on the resource group (as weesite's bootstrap does): for example $5 a month, emails
   at 80% actual and 100% forecast.
6. **Alert** (optional, about $0.10 a month): a metric alert on the app's request count, for
   example over 1000 in an hour, emailing the subscription owners.
7. **Kill switch**: a `just disable` recipe (maintainer only) that sets ingress to internal or the
   replicas to zero, and `just enable` to undo it.

Not used: Front Door with WAF (about $35 a month base), API Management (more than the app),
Container Apps built-in authentication (it doesn't send the `401` with `resource_metadata` that
MCP clients need, so the app would still have to handle discovery).

### Cost estimate

Consumption list prices (check the calculator for the chosen region): vCPU $0.000024 per second
active, memory $0.000003 per GiB-second, requests $0.40 per million after 2 million. The monthly
free grant (180,000 vCPU-seconds, 360,000 GiB-seconds, 2 million requests) is per subscription and
weesite already uses it, so count from zero.

| Item | Monthly |
| --- | --- |
| Container App awake: 0.25 vCPU + 0.5 GiB ≈ $0.027 an hour. 30 uses × 10 min (with cool-down) ≈ 5 h | ≈ $0.15 |
| Warm hours (added 2026-12-02, phase 6): one idle replica 07:00-23:00 Budapest time, at the idle vCPU price ($0.000003 a second): 0.25 vCPU + 0.5 GiB ≈ $0.0081 an hour × 16 h × 30.4 days | ≈ $3.95 |
| Worst case, one replica awake all month | ≈ $19.50 |
| Container Apps environment (consumption only, no workload profiles) | $0 |
| Key Vault (a few secret reads per revision start) | ≈ $0 |
| State storage account and state Key Vault keys | < $0.10 |
| DNS records in weesite's existing zone | $0 |
| Managed certificate, GHCR public image, Entra app registration | $0 |
| Log Analytics | $0 by default (see below) |
| **Expected total** | **under $1; about $4.30 with the warm hours** |

Logs: start with no Log Analytics workspace (`logs_destination` empty) and use
`az containerapp logs show` (live console stream) when debugging. A variable turns on a workspace
with a 0.05 GB daily cap and 30-day retention when longer history is needed.

**Verify** the Container Apps environment quota per region in the subscription (weesite already has
two environments in `polandcentral`).

## Azure infrastructure

Region: `polandcentral` for the app (as weesite's environments), unless the quota check says
otherwise. Names follow the Cloud Adoption Framework with a short workload name, for example
`hutransit`: `rg-hutransit-prod`, `cae-hutransit-prod`, `ca-hutransit`, `id-hutransit-app`,
`kv-hutransit-prod-<hash>` (Key Vault names are at most 24 characters).

`infra/bootstrap` (run locally by the owner, once, as in weesite):

- State resource group, storage account (Entra ID only, shared keys off, versioning, soft delete;
  LRS is enough here) with containers `bootstrap` and `prod`, state Key Vault with one key per state
  (`prevent_destroy` on all of them).
- `rg-hutransit-prod` with its budget.
- Identities with federated credentials: `id-hutransit-plan` (pull requests through the `plan`
  environment with a reviewer, and `main`), `id-hutransit-apply-prod` (environment `prod`). Roles as
  weesite's, minus storage data roles; the apply identity needs Contributor on the resource group,
  a conditional Role Based Access Control Administrator limited to Key Vault Secrets User for
  service principals, Key Vault Secrets Officer (for the app's vault), and Graph
  `Application.ReadWrite.OwnedBy` for the app registration.
- GitHub environments `plan` and `prod` (deploy from `main` only, `prod` with the owner as
  reviewer), their secrets and the repository variables for the state.
- Resource provider registration (`Microsoft.App`, `Microsoft.KeyVault`, `Microsoft.ManagedIdentity`,
  `Microsoft.Consumption`, …).

`infra/app` (applied by CI):

- Container Apps environment (consumption only, no logs by default).
- User-assigned identity for the app; Key Vault Secrets User on the BKK key secret only.
- Key Vault (RBAC, purge protection): secret `bkk-api-key`. OpenTofu creates the vault, not the
  secret's value; a recipe sets the value (below).
- Container App: port 8080, external ingress, `ip_security_restriction` allow rules, 0 to 1 replicas,
  HTTP scale rule, startup/liveness/readiness on `/healthz`, secret as a Key Vault reference, the
  environment variables listed under the entry point, image ignored by OpenTofu (placeholder until
  the first deploy).
- Custom domain `hu-transit.mcp.gergodrazsdik.com`, managed certificate with **CNAME validation**
  (HTTP validation would be blocked by the allowlist), azapi binding, as weesite's `domain.tf`.
- Entra app registration, service principal, scope, owner assignment.
- Inputs only from GitHub variables and secrets (`TF_VAR_*`): domain, allowed CIDRs, owner object
  ID, tenant ID, budget e-mail. Nothing deployment-specific in committed files.

Setting the BKK key: `just bkk-key` (maintainer only) pipes `pass show bkk/<entry>` into
`az keyvault secret set --file /dev/stdin` (never on the command line). Use a **separate** free key
from <https://opendata.bkk.hu> for the remote deployment (for example pass entry
`bkk/futar-api-key-remote`), so it can be revoked or rate-limited without affecting the local box.
A new secret version needs a new revision to be picked up (`just restart`).

## DNS and custom domain

The record names in weesite's zone are relative to `gergodrazsdik.com`:

| Type | Name | Value |
| --- | --- | --- |
| CNAME | `hu-transit.mcp` | the Container App's default FQDN (`ca-hutransit.<env-id>.polandcentral.azurecontainerapps.io`) |
| TXT | `asuid.hu-transit.mcp` | the app's `custom_domain_verification_id` (same subscription as weesite, so the same value as weesite's `asuid` record) |

Order, because Container Apps only adds a hostname whose records already exist:

1. Apply `infra/app` with the domain variable empty (the app on its default hostname).
2. Add the two records to weesite's `PROD_DNS_RECORDS` variable (owner, GitHub settings), then run
   weesite's `infra-apply` (prod approval).
3. Set the domain variable here and apply: hostname, certificate (a few minutes), binding.

Later MCP servers under `mcp.gergodrazsdik.com` can add records the same way. If there get to be
several, delegating `mcp.gergodrazsdik.com` to its own zone (about $0.50 a month, and an NS record
type in weesite's `dns_records`) would decouple them; not needed now.

## CI/CD and supply chain

Adapted from weesite's workflows, actions pinned to SHAs (`pinact`), checked by `actionlint` and
`zizmor`:

- `lint`: markdownlint, yamllint, actionlint, zizmor, shellcheck, hadolint, ruff, typos, gitleaks,
  `claude plugin validate` if it can run in CI (otherwise a JSON schema check of the manifests).
- `infra-static`: `tofu fmt -check`, `validate`, TFLint, Checkov (policy with conftest only if worth
  copying).
- `infra-plan` on pull requests (plan identity, `plan` environment approval), `infra-apply` on
  `main` (prod approval), `drift` weekly. Never print plan text: counts and addresses only.
- `image`: build, SBOM (syft), scan (grype, fail on fixed high/critical), push to GHCR by digest,
  then deploy with `az containerapp update --image …@sha256:…`. The deploy can't call the public
  URL (GitHub runners aren't on the allowlist): wait for the new revision's `healthState` and
  `runningState` through the Azure API instead. Make the GHCR package public once (Container Apps
  pulls without credentials).
- `upstream-watch` weekly: compare upstream's default branch with the pinned commit and open an
  issue when it moved. The review itself stays local in `sbx` (`just upstream-diff`), then
  `just bump <sha>` with a `REVIEW.md` entry.
- Dependabot for GitHub Actions and OpenTofu providers. **Verify** whether Dependabot's docker
  ecosystem reads a file named `Containerfile`; if not, keep `just bump-bases`.
- Repository settings: default branch `main`, a ruleset requiring signed commits and the checks,
  no merge commits (weesite's `github-settings` recipe and `.github/rulesets/` are the model).

## Plugin and skill

The repository is also a plugin marketplace:

```text
.claude-plugin/marketplace.json        marketplace "hu-transit", one plugin
plugins/hu-transit/
  .claude-plugin/plugin.json           name "hu-transit", version, description, author, license
  .mcp.json                            { "mcpServers": { "hu-transit": { "type": "http",
                                         "url": "https://hu-transit.mcp.gergodrazsdik.com/mcp" } } }
  skills/hu-transit/SKILL.md           when and how to use the tools
  README.md                            (40+ words: what it does, how to use it, what data it sends)
  LICENSE
```

The skill teaches what the tool descriptions don't: stop names are Hungarian (accents matter, try
`find_stop` first and use its IDs), times are Budapest local time, which tool fits which question
(`departures` for "when is the next…", `plan_trip` for A to B within Budapest, `train_connections`
for MÁV between cities, `service_alerts` for disruptions), how to present results briefly (line,
direction, minutes until departure, delay), and to check alerts when a line looks wrong. Tool names
are the same in the local box, so the skill also helps in Claude Code with the local server.
(Since 2026-12-02 the box is archived and Claude Code uses the remote server, see the status.)

Install: claude.ai **Customize > Plugins > Add marketplace** with this repository's URL, then
connect the bundled connector on the plugin's **Connectors** tab and sign in with Microsoft.
A release workflow attaches a zip of `plugins/hu-transit` for **Upload plugin**.

**Verify** (done 2026-12-02: it does, see the status above): whether the plugin's **Connectors**
tab lets you enter your own OAuth client ID (Entra has no DCR or CIMD). If not, add the connector
by URL under **Customize > Connectors** with the client ID, keep the same URL in `.mcp.json` so
Claude shows one set of tools, and say so in the plugin's README.

Known trade-off (didn't happen, 2026-12-02): the plugin syncs into Claude Code, which was expected
to connect from this machine and be blocked by the allowlist. It isn't: Claude Code uses the
account's connector, which reaches the server from Anthropic's addresses.

## Repository, licence and credit

- MIT-0 for this repository's own files (`LICENSE`, done).
- README credits upstream (author, link, MIT) and states that contributions aren't accepted (done).
- `NOTICE`: upstream's copyright line and full MIT text, explaining that the container image
  includes upstream code under MIT.
- The image ships upstream's `LICENSE` (above). The plugin needs no upstream notice (it contains no
  upstream code), but its README links upstream.
- Turn off wiki and projects. Issues stay open for now; decide whether to turn them off too.
- Public repo hygiene: no tenant, subscription or object IDs, no e-mail addresses, no plan output;
  gitleaks in the hooks and in CI.

## Phases

Each phase ends with its checks passing and a signed commit or PR.

1. **Repository basics**: `justfile`, lefthook (as weesite: lint on commit, signed commits),
   `.editorconfig`, lint configs, `NOTICE`, `REVIEW.md` copied from the box.
2. **Container and entry point**: Containerfile, `src/hu_transit_remote/`, tests, `just build smoke
   smoke-auth scan`. Auth is tested against a local JWKS; no Azure yet.
3. **Bootstrap**: `infra/bootstrap` adapted from weesite; the owner runs `bootstrap-first-run`,
   `bootstrap-apply`, `bootstrap-migrate`.
4. **App infrastructure without the domain or sign-in**: environment, Key Vault, identity, app with
   the allowlist, budget; `just bkk-key`; first image deploy through CI. Check the allowlist
   (403 from home, no replica started).
5. **Domain**: records in weesite's variable, weesite apply, then the custom domain here.
6. **Sign-in spike, then sign-in**: app registration with the Application ID URI; add the connector
   in claude.ai with the client ID; work through the Entra **Verify** items (metadata, public client,
   verified domain). Then lock down `ALLOWED_OIDS` and the scope check.
7. **Plugin and skill**: marketplace, plugin, skill, release zip; test in claude.ai web, mobile,
   Claude in Chrome and Desktop.
8. **Hardening and docs**: rate limits tuned, request alert, kill switch, drift and upstream-watch
   workflows, README with setup and costs; add the project to `~/projects/PROJECTS.md` and its
   updates to the `update-sources` skill's `check-updates` (from a home-directory session).

## Verify list

- FastMCP 4.1.6: HTTP app factory and stateless option names; built-in JWT verifier, remote auth
  provider and rate-limit middleware, and whether they serve the RFC 9728 metadata and `401`.
- Entra: `https` Application ID URI without a verified domain; public client code redemption for
  `https://claude.ai/api/mcp/auth_callback`; whether Claude accepts Entra's OIDC metadata without
  `code_challenge_methods_supported` (else the metadata shim).
- Container Apps: denied IPs don't wake a scaled-to-zero app; cool-down attribute in azurerm;
  environment quota in `polandcentral`; cold start time against Claude's 10-second limit.
- Claude: own OAuth client on a plugin's bundled connector; whether Claude in Chrome uses the
  account's connectors; the mobile OAuth issue.
- Dependabot and `Containerfile`.
