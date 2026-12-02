# infra/app

prod's resources, applied by the `infra-apply` workflow (plan with the read-only plan identity,
apply with the apply identity after the reviewer's approval). The resource group, its budget and
the identities come from [infra/bootstrap](../bootstrap/README.md).

| File | Resources |
| --- | --- |
| `main.tf` | Container Apps environment `cae-hutransit-prod` (consumption only), the app's managed identity `id-hutransit-app`, an optional Log Analytics workspace (`logs`, off by default) |
| `keyvault.tf` | Key Vault `kv-hutransit-prod-<hash>` (RBAC, purge protection) with the secret `bkk-api-key`: a placeholder made through the management plane and never updated after that (any update would send the placeholder again); `just bkk-key` stores the real key, so no state or plan holds it. The app's identity reads it (Key Vault Secrets User) |
| `containerapp.tf` | Container App `ca-hutransit`: 0 to 1 replica of 0.25 vCPU and 0.5 GiB, a 120-second cool-down, one replica kept up 07:00-23:00 Budapest time (`warm_hours`: a cold start is longer than Claude waits), probes on `/healthz`, the BKK key as a Key Vault reference, ingress only from Anthropic's ranges and DigiCert's validation addresses ([ADR 0003](../../docs/adr/0003-certificate-and-allowlist.md)). The image is ignored after creation: the `image` workflow deploys by digest |
| `domain.tf` | With `custom_domain`: the hostname, a managed certificate (CNAME validation) and its binding ([ADR 0002](../../docs/adr/0002-dns-in-the-dns-repository.md)) |

## Inputs

All from the bootstrap's GitHub secrets and variables, passed as `TF_VAR_*` by the workflows:
`TF_STATE_*`, `MCP_HOSTNAME`, `AZURE_TENANT_ID`, `ENTRA_CLIENT_ID`, `ALLOWED_OIDS`. One repository
variable is set by hand: `CUSTOM_DOMAIN` (`true` once dg-dns has the records), then run
`infra-apply` by hand.

## First deploy

1. Push: the `image` workflow builds and pushes `ghcr.io/<owner>/hu-transit-mcp`, and its deploy
   job warns that the app doesn't exist yet.
2. Make the package public once (GitHub, Packages, hu-transit-mcp, Package settings): Container
   Apps pulls without credentials.
3. Approve `infra-apply` (it waits in the `prod` environment): it creates everything, with the
   image tagged `main`.
4. `just bkk-key` stores the BKK key and restarts the app.
5. Re-run the `image` workflow's deploy job, so the app runs the image by digest.

Check the allowlist from here: `curl -sI "$(just url)/healthz"` answers `403` from any address
outside it.
