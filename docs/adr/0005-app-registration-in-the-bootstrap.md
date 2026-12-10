# 0005: The Entra app registration in the bootstrap

- Status: accepted (2026-12-02); amended by [0006](0006-separate-oauth-client.md) (Claude's client
  is a second registration)
- Date: 2026-12-02
- Amends: the brief's "Sign-in with Entra ID" (where the app registration lives) and the apply
  identity's Graph permission in "Azure infrastructure"

## Context and problem statement

The brief put the app registration in `infra/app`, owned by the apply identity with Microsoft Graph
`Application.ReadWrite.OwnedBy`, as Weesite does. But this project also sets the service principal's
"assignment required" and assigns the owner to it, so nobody else in the tenant gets a token.
Assigning a user (`POST /servicePrincipals/{id}/appRoleAssignedTo`) needs Graph
`AppRoleAssignment.ReadWrite.All`
([Microsoft Graph](https://learn.microsoft.com/en-us/graph/api/serviceprincipal-post-approleassignedto)).
That permission lets its holder grant any app any permission, Graph's own included: in effect
tenant-wide control. A CI identity must not have it. Weesite doesn't assign users, so it never needed
it.

## Considered options

1. **App registration in `infra/app`, assignment by the apply identity:** needs
   `AppRoleAssignment.ReadWrite.All` in CI. Rejected.
2. **App registration in `infra/app`, no assignment required:** any user of the tenant could get a
   token; the server's `ALLOWED_OIDS` check would be the only gate.
3. **App registration in the bootstrap:** the runner (Global Administrator, who already grants the
   bootstrap's roles) creates the registration, the service principal and the assignment.

## Decision outcome

Chosen option: 3.

- `infra/bootstrap/signin.tf` creates the app registration (single tenant, Application ID URI
  `https://<mcp_hostname>/mcp`, scope `mcp.access`, v2 tokens, a public client with Claude's
  redirect URI), its service principal with assignment required, and the default-access assignment
  for the runner and `allowed_user_object_ids`.
- The bootstrap writes the client ID and the allowed object IDs to GitHub secrets (`ENTRA_CLIENT_ID`,
  `ALLOWED_OIDS`), which `infra/app` passes to the Container App.
- Neither CI identity has any Microsoft Graph permission, not even `Application.Read.All`.

### Consequences

- Two gates stay: Entra issues tokens only to assigned users, and the server accepts only the
  object IDs in `ALLOWED_OIDS`.
- Changing the app registration (likely during the sign-in spike: public versus confidential
  client, redirect URIs) means editing `signin.tf` and running `just bootstrap-apply` locally. CI
  can't change it, by design.
- If the spike needs a client secret (a web platform redirect), the secret would be made here too,
  and stored in the app's Key Vault by the runner, not in a state: keep the state free of secrets.
- The bootstrap runner must hold directory rights to create apps and assign users (Global
  Administrator, or Privileged Role Administrator with Application Administrator).
