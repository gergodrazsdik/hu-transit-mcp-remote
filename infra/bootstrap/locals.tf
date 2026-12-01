locals {
  workload    = "hutransit"
  environment = "prod"

  # The GitHub environment pull request plans run in: each waits for a reviewer's approval, and
  # only its jobs can sign in as the plan identity from a pull request.
  plan_environment = "plan"

  # Names follow the Cloud Adoption Framework's abbreviations. The state names are also used by
  # the backend and the encryption key provider (backend.tf), so they may only depend on
  # variables.
  state_resource_group_name  = "rg-${local.workload}-tfstate"
  state_storage_account_name = "st${local.workload}state${var.name_suffix}"
  state_key_vault_name       = "kv-${local.workload}-tf-${var.name_suffix}" # at most 24 characters
  state_key_vault_uri        = "https://${local.state_key_vault_name}.vault.azure.net"

  # One state container and one encryption key per state: the bootstrap's own and prod's.
  states = toset(["bootstrap", local.environment])

  tags = {
    workload   = local.workload
    managed-by = "opentofu"
  }
  shared_tags = merge(local.tags, { environment = "shared" })
  prod_tags   = merge(local.tags, { environment = local.environment })

  # GitHub's immutable OIDC subject: owner and repository with their IDs, so a renamed or
  # re-created repository can't reuse the trust.
  github_subject = format(
    "repo:%s@%s/%s@%s",
    var.github_owner, data.github_user.owner.id,
    var.github_repository, data.github_repository.this.repo_id,
  )

  # The MCP endpoint: Claude's resource value, and the app registration's Application ID URI.
  mcp_resource_url = "https://${var.mcp_hostname}/mcp"

  # Who may sign in: the bootstrap runner, and anyone in allowed_user_object_ids.
  allowed_users = toset(concat([data.azurerm_client_config.current.object_id], var.allowed_user_object_ids))
}

data "azurerm_client_config" "current" {}
