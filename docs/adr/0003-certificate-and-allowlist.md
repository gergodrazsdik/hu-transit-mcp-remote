# 0003: Managed certificate with DigiCert in the allowlist

- Status: accepted (maintainer, 2026-11-30)
- Date: 2026-11-30
- Amends: the brief's "Flood and cost protection" (layer 1) and the custom domain in
  "Azure infrastructure"

## Context and problem statement

The brief allows only Anthropic's outbound ranges (`160.79.104.0/21`, `153.61.208.0/20`) on the
ingress and uses a free managed certificate with CNAME validation, assuming that DNS validation
doesn't need the app to be reachable.

That assumption is wrong. Since 2025-08-15, Container Apps managed certificates are issued and
renewed only when the app is "publicly accessible from the DigiCert IP addresses", for every
validation method; an app restricted by IP "must bring your own certificate", and existing
certificates stay valid until they expire
([microsoft/azure-container-apps#1542](https://github.com/microsoft/azure-container-apps/issues/1542),
[Custom domains and managed certificates](https://learn.microsoft.com/en-us/azure/container-apps/custom-domains-managed-certificates)).
Container Apps doesn't add DigiCert's addresses to IP restrictions by itself. Weesite isn't
affected because it has no allowlist.

## Considered options

1. **Allow DigiCert's validation addresses as well:** 12 addresses on
   [DigiCert's list](https://knowledge.digicert.com/alerts/ip-address-domain-validation) (last
   changed 2026-05-06). Microsoft's own advice. Risk: a renewal fails if DigiCert changes the list.
2. **Bring our own certificate:** Let's Encrypt through a DNS challenge from a scheduled workflow,
   stored in Key Vault. The allowlist stays Anthropic-only, but it needs write access to the DNS
   zone (now in another repository, [ADR 0002](0002-dns-in-the-dns-repository.md)) and an ACME
   client to pin and review.
3. **No IP allowlist:** sign-in and rate limits only; anything on the internet can wake the replica.

## Decision outcome

Chosen option: 1, as the maintainer chose (2026-11-30).

| Part | Decision |
| --- | --- |
| Allowlist | Two variables, `anthropic_cidrs` and `certificate_validation_ips` (DigiCert's addresses as `/32`), turned into `ip_security_restriction` allow rules. Both from GitHub variables, so an update needs no code change |
| Validation | CNAME for the subdomain, as Weesite's `www`. If Azure moves subdomains to HTTP validation, the same DigiCert rule covers it |
| Renewal check | The weekly `drift` workflow reads the certificate's expiry through the Azure API and fails when it's under 30 days away |
| List changes | When the check fails, compare DigiCert's list with the variable, update it, and let Container Apps retry |

### Consequences

- DigiCert's validation servers can reach the app. They get the same `401` as anyone without a
  token, so they can't call tools or spend the BKK quota; they could wake the replica, which they
  do only around issuance and renewal.
- The brief's check that denied requests don't wake a scaled-to-zero app stays: no docs say either
  way.

## Amendment (2026-12-02): the lists live in the code

The two lists are `infra/app` variables with defaults in `variables.tf` (`anthropic_cidrs`,
`certificate_validation_ips`), not GitHub variables: they're public, and a change goes through a
commit and `infra-apply` like any other. The renewal check in the weekly `drift` workflow is still
to come (phase 8). The managed certificate resource shows no expiry date through the API
(`expirationDate` is empty), so the check reads `notAfter` from the certificate the domain serves.
The runners aren't on the allowlist, but the TLS handshake is answered before the IP rules refuse
the request.
