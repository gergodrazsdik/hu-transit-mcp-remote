# 0006: A separate OAuth client registration for Claude

- Status: accepted (maintainer, 2026-12-11)
- Date: 2026-12-11
- Amends: [0005](0005-app-registration-in-the-bootstrap.md) (one app registration, both Claude's
  client and the API)

## Context and problem statement

Claude asked the maintainer to sign in again about once a day, although Entra ID refresh tokens
last 90 days. The tenant's sign-in logs for the app registration showed the same sequence each
time (2026-12-04 and 2026-12-08):

1. An interactive sign-in, then a successful non-interactive one seconds later: Claude redeeming
   the authorization code.
2. The next non-interactive sign-in, once the access token had expired (80 minutes to 3 hours
   later), from Anthropic's range: failed with **AADSTS90009**, "Application is requesting a token
   for itself. This scenario is supported only if resource is specified using the GUID based App
   Identifier."

So no refresh ever succeeded. One registration was both Claude's OAuth client and the API the
tokens are for. When an app requests a token for itself, Entra wants the resource named by its
client ID. Claude names it by the MCP URL (the `resource` parameter, RFC 8707), and the URL has to
be the Application ID URI, or the token request fails with AADSTS9010010. Why the code
redemption passes this check was not found out.

## Considered options

1. **Two registrations:** the API keeps the Application ID URI, the scope and the tokens'
   audience; a second registration is Claude's public client, pre-authorized for the scope.
2. **Name the API by its client ID** (`api://<client ID>`): Claude sends the MCP URL as the
   resource, which must match an Application ID URI. Not possible.
3. **Live with it:** sign in once a day or more.

## Decision outcome

Chosen option: 1.

- `hu-transit-mcp` (the API): Application ID URI `https://<mcp_hostname>/mcp`, scope `mcp.access`,
  v2 tokens, assignment required. No redirect URI any more. Its client ID stays the tokens'
  audience (`ENTRA_CLIENT_ID`), so `infra/app` and the server don't change.
- `hu-transit-mcp-claude` (the client): a public client with Claude's redirect URI, the
  `mcp.access` scope in its required permissions, pre-authorized on the API
  (`azuread_application_pre_authorized`) so nobody is asked to consent to it, assignment required
  with the same users.
- `just client-id` prints the client's ID; the bootstrap also outputs it (`claude_client_id`).

### Consequences

- The maintainer runs `just bootstrap-apply`, then reconnects the connector in claude.ai with the
  new client ID (`just client-id`). Until then the connector fails: the old client ID has no
  redirect URI any more.
- Check: after a sign-in, the tenant's non-interactive sign-ins for `hu-transit-mcp-claude` show
  successful refreshes past the first hour, and Claude stops asking.
- Three gates stay: assignment to the client, assignment to the API, and the server's
  `ALLOWED_OIDS`.
