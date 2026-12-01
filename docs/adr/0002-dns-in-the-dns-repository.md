# 0002: DNS records in the shared DNS repository

- Status: accepted (maintainer, 2026-11-30); amended 2026-12-01 (dg-dns is live)
- Date: 2026-11-30
- Supersedes: the brief's "DNS" finding and "DNS and custom domain" section, phase 5

## Context and problem statement

The brief put this project's two records (CNAME and `asuid` TXT) in the `gergodrazsdik.com` zone,
which Weesite's prod state owns, through Weesite's `PROD_DNS_RECORDS` variable. Every change would
then need a Weesite apply, and this project would depend on Weesite's deployments.

What was found:

- An Azure DNS record set is a child resource of its zone, so it always lives in the zone's
  resource group. Record-set-level RBAC exists, but the record still lives and dies with the zone.
- A delegated child zone (`hu-transit.mcp.gergodrazsdik.com` or `mcp.gergodrazsdik.com`) in this
  project's resource group works (about $0.50 a month, one NS record in the parent set once), but
  two more projects with DNS needs are lined up, and per-project zones multiply that.

## Decision outcome

The maintainer decided (2026-11-30, together with a Weesite session) on a separate OpenTofu
repository for DNS that owns the `gergodrazsdik.com` zone and writes every service's records,
Weesite's included. Weesite gets a mode where it has a domain but doesn't touch DNS. That work is
outside this repository and not done yet; this project waits for it before phase 5.

This project's side:

| Part | Decision |
| --- | --- |
| Zone and records | None in this project's state. No DNS provider rights for this project's identities |
| Records it needs | CNAME `hu-transit.mcp` to the Container App's ingress hostname (`ca-hutransit.<env-id>.polandcentral.azurecontainerapps.io`), and TXT `asuid.hu-transit.mcp` with the app's `custom_domain_verification_id` |
| Handing them over | `infra/app` outputs both records and the apply job summary prints them. The DNS repository reads the values with data sources (`azurerm_container_app` in `rg-hutransit-prod`, predictable names) or keeps a copy in its variables; never `terraform_remote_state` (the state is encrypted with a Key Vault key) |
| Reader access | The DNS repository's identity needs Reader on `rg-hutransit-prod` for its data sources. The DNS repository grants it: it keeps the list of resource groups it reads (maintainer, 2026-11-30). Nothing for this project to do |
| Custom domain | Here, as in the brief: hostname, free managed certificate with CNAME validation, `azapi` binding ([ADR 0003](0003-certificate-and-allowlist.md) for the allowlist) |
| Order | 1. Apply `infra/app` with the domain variable empty. 2. The DNS repository adds the two records. 3. Set the domain variable here and apply: hostname, certificate, binding |

### Consequences

- This project never depends on Weesite.
- It depends on the DNS repository once, for two records that change only if the Container App or
  its environment is recreated. Certificate renewal needs the CNAME to stay as it is.
- Phases 1 to 4 and the auth spike against the default hostname don't need DNS; the custom domain
  waits. The Entra Application ID URI is on the custom domain, so the sign-in spike with claude.ai
  waits for it too.
- The brief's idea of delegating `mcp.gergodrazsdik.com` later is dropped.

## Amendment (2026-12-01): dg-dns

The DNS repository is `~/projects/dg-dns` (private), and Weesite has moved to it. Static records
are entries in its `dns/records.auto.tfvars`, but a Container App's custom domain records aren't:
`dns/weesite.tf` reads them from Weesite's live resources with `azapi` data sources (the app's
`properties.configuration.ingress.fqdn` and `properties.customDomainVerificationId`, the
environment's `properties.staticIp`), with Reader on its resource group, so they follow the app
when it or its environment is replaced. This project's records come the same way:

- dg-dns reads `ca-hutransit` (and, for an apex only, `cae-hutransit-prod`) in `rg-hutransit-prod`
  and writes CNAME `hu-transit.mcp` to the app's ingress FQDN and TXT `asuid.hu-transit.mcp` with
  its verification ID. Its identity needs Reader on `rg-hutransit-prod`, granted on dg-dns's side.
- Today dg-dns's `weesite` variable holds one app. Adding this one means generalising it into a
  list of Container Apps (resource group, app, environment, hostnames), a change made from a dg-dns
  session. Until then the custom domain (phase 5) waits; nothing else does.
- The data sources fail while `ca-hutransit` doesn't exist, so dg-dns adds this app only after the
  first `infra/app` apply. The order stays: apply here without the domain, dg-dns apply, apply here
  with the domain.
- `infra/app` still outputs the resource names and hostname dg-dns needs, for the hand-over.
- dg-dns's CAA record already allows `digicert.com` (Container Apps' managed certificates), so no
  CAA change is needed.
- Nothing in this project creates or changes DNS records, with OpenTofu, `az` or the portal.
