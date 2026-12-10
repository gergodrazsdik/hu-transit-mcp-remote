# infra/bootstrap

A one-off OpenTofu root that prepares the subscription, the Entra tenant and the GitHub repository.
The maintainer runs it locally, once, then again only to change what it manages. CI never runs it.
Adapted from Weesite's bootstrap.

## What it creates

| Area | Resources |
| --- | --- |
| State | `rg-hutransit-tfstate` with a storage account (`sthutransitstate<suffix>`: LRS, blob versioning, 30-day soft delete, shared keys off, Entra ID only) and one container per state: `bootstrap`, `prod` |
| Encryption | Key Vault `kv-hutransit-tf-<suffix>` (RBAC, purge protection, 90-day soft delete) with one RSA key per state, used by OpenTofu's `azure_vault` key provider |
| App resource group | `rg-hutransit-prod`, with a monthly budget (alerts at 80% spent and 100% forecast) |
| Identities | User-assigned managed identities with GitHub federated credentials (no client secrets), in the state resource group: `id-hutransit-plan` and `id-hutransit-apply-prod` |
| Sign-in | Two Entra app registrations and their service principals ([signin.tf](signin.tf), [ADR 0005](../../docs/adr/0005-app-registration-in-the-bootstrap.md), [ADR 0006](../../docs/adr/0006-separate-oauth-client.md)): the API `hu-transit-mcp` (Application ID URI `https://<mcp_hostname>/mcp`, scope `mcp.access`, v2 tokens) and Claude's OAuth client `hu-transit-mcp-claude` (public client with Claude's redirect URI, pre-authorized for `mcp.access`); assignment required on both, the runner assigned |
| Resource providers | Registers what the bootstrap and `infra/app` use (azurerm 5.x registers nothing by default) |
| GitHub | Environments `prod` (deploys from the default branch only, after a reviewer's approval) and `plan` (pull request plans, from any branch, after a reviewer's approval); admins can't bypass either. Their secrets, repository secrets and variables, and Dependabot secrets |

The storage account, containers, Key Vault and keys have `prevent_destroy`: losing them loses the
states or the means to decrypt them.

## Identities and roles

| Identity | Trusted subject | Roles |
| --- | --- | --- |
| `id-hutransit-plan` | `environment:plan` (pull request plans, after approval), `ref:refs/heads/<default branch>` (the plan before an apply, drift) | Reader on `rg-hutransit-prod`, and a custom role with only Container Apps `listSecrets` there; Storage Blob Data Reader on the `prod` container; Key Vault Crypto User on the `prod` key |
| `id-hutransit-apply-prod` | `environment:prod` | Contributor on `rg-hutransit-prod`; Role Based Access Control Administrator there, limited by a condition to assigning Key Vault Secrets User to service principals; Storage Blob Data Contributor on the `prod` container; Key Vault Crypto User on the `prod` key |
| the runner (you) | | Key Vault Crypto Officer on the state vault, Storage Blob Data Contributor on the `bootstrap` container, Key Vault Secrets Officer on `rg-hutransit-prod` (for `just bkk-key`) |

- Neither CI identity has a Microsoft Graph permission: the app registrations are made here, where
  assigning users needs the runner's directory rights anyway (ADR 0005).
- Subjects use GitHub's immutable format, `repo:<owner>@<owner-id>/<repo>@<repo-id>:...`, so a
  renamed or re-created repository doesn't inherit the trust.
- The plan identity can't write the state, so plans run with `-lock=false`.
- No state holds a secret: Claude's client is a public client, and the BKK key is stored with
  `just bkk-key`, outside OpenTofu. So there's no audit log of state reads (Weesite has one).
- The runner needs Global Administrator (or Privileged Role Administrator and Application
  Administrator) in the tenant: it creates the app registrations and assigns users to them.

## GitHub secrets and variables

| Name | Where | Value |
| --- | --- | --- |
| `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID` | environment secrets (`prod`) | the apply identity |
| `AZURE_PLAN_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID` | repository and Dependabot secrets | the plan identity (plan jobs on the default branch have no environment) |
| `ENTRA_CLIENT_ID`, `ALLOWED_OIDS` | repository and Dependabot secrets | the API registration's client ID (the tokens' audience), and the object IDs of the users who may sign in (the runner and `allowed_user_object_ids`), for `infra/app` |
| `TF_STATE_RESOURCE_GROUP`, `TF_STATE_STORAGE_ACCOUNT`, `TF_STATE_KEY_VAULT_URI` | repository variables | where the `infra/app` state lives; its container and key are named `prod` |
| `MCP_HOSTNAME` | repository variable | the public hostname |

Azure and Entra IDs are secrets so that the public workflow logs mask them.

## Running it

1. Sign in: `az login` as a Global Administrator of the tenant, with the subscription selected;
   `gh auth login` with admin rights on the repository (or a token in `GITHUB_TOKEN`).
2. Copy [bootstrap.auto.tfvars.example](bootstrap.auto.tfvars.example) to `bootstrap.auto.tfvars`
   (gitignored) and fill it in.
3. `just bootstrap-first-run`: writes a gitignored `first_run_override.tf` (local backend, no
   encryption), because the first run can't use the storage account and Key Vault it creates.
4. `just bootstrap-apply`: creates everything, with the state in `terraform.tfstate` on your disk.
   It waits two minutes for the new Key Vault roles to reach the data plane.
5. `just bootstrap-migrate`: moves the state into the `bootstrap` container, encrypted, and runs a
   plan, which should show no changes. Then delete `terraform.tfstate` and
   `terraform.tfstate.backup` here.

After that, `just bootstrap-plan` and `just bootstrap-apply` use the remote, encrypted state.

## Checks

`just lint-infra` (and the `infra-static` workflow) runs `tofu fmt`, `tofu validate`, TFLint and
Checkov on every root.
