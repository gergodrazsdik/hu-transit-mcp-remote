# GitHub environments, secrets and variables. Created here, never by hand.

data "github_repository" "this" {
  full_name = "${var.github_owner}/${var.github_repository}"
}

data "github_user" "owner" {
  username = var.github_owner
}

data "github_user" "reviewer" {
  for_each = toset(var.reviewers)

  username = each.key
}

# prod deploys only from the default branch and waits for a reviewer; self-review is allowed while
# there is one maintainer. Admins can't bypass it: a bypass would also lift the branch policy, and
# let another branch's run sign in as the apply identity.
resource "github_repository_environment" "prod" {
  repository          = data.github_repository.this.name
  environment         = local.environment
  can_admins_bypass   = false
  prevent_self_review = false

  reviewers {
    users = [for u in data.github_user.reviewer : tonumber(u.id)]
  }

  deployment_branch_policy {
    protected_branches     = false
    custom_branch_policies = true
  }
}

resource "github_repository_environment_deployment_policy" "prod_main" {
  repository     = data.github_repository.this.name
  environment    = github_repository_environment.prod.environment
  branch_pattern = data.github_repository.this.default_branch
}

# Pull request plans run in this environment, from any branch: each waits for a reviewer's
# approval, given after reading the pull request, its workflow changes included. Only its jobs can
# sign in as the plan identity from a pull request (identities.tf).
resource "github_repository_environment" "plan" {
  repository          = data.github_repository.this.name
  environment         = local.plan_environment
  can_admins_bypass   = false
  prevent_self_review = false

  reviewers {
    users = [for u in data.github_user.reviewer : tonumber(u.id)]
  }
}

# Azure and Entra IDs are secrets, so public workflow logs mask them.
locals {
  tenant_id = data.azurerm_client_config.current.tenant_id

  prod_secrets = {
    AZURE_CLIENT_ID       = azurerm_user_assigned_identity.apply.client_id
    AZURE_TENANT_ID       = local.tenant_id
    AZURE_SUBSCRIPTION_ID = var.subscription_id
  }

  # infra/app's inputs from Entra: the plan jobs run without an environment, so these are
  # repository secrets, for the apply job too.
  app_secrets = {
    ENTRA_CLIENT_ID = azuread_application.mcp.client_id
    ALLOWED_OIDS    = join(",", sort(tolist(local.allowed_users)))
  }

  # A client ID alone signs nobody in: the federated credential's subject decides. Fork pull
  # requests get no secrets, and so no plan.
  repository_secrets = merge(local.app_secrets, {
    AZURE_PLAN_CLIENT_ID  = azurerm_user_assigned_identity.plan.client_id
    AZURE_TENANT_ID       = local.tenant_id
    AZURE_SUBSCRIPTION_ID = var.subscription_id
  })

  # Dependabot's runs get Dependabot secrets, not Actions secrets: these let its pull requests'
  # plans sign in too, once approved in the plan environment.
  dependabot_secrets = local.repository_secrets

  # Where the infra/app state lives (a container and a key named after the environment), and the
  # public hostname.
  repository_variables = {
    TF_STATE_RESOURCE_GROUP  = azurerm_resource_group.state.name
    TF_STATE_STORAGE_ACCOUNT = azurerm_storage_account.state.name
    TF_STATE_KEY_VAULT_URI   = local.state_key_vault_uri
    MCP_HOSTNAME             = var.mcp_hostname
  }
}

resource "github_actions_environment_secret" "prod" {
  for_each = local.prod_secrets

  repository  = data.github_repository.this.name
  environment = github_repository_environment.prod.environment
  secret_name = each.key
  value       = each.value
}

resource "github_actions_secret" "repository" {
  for_each = local.repository_secrets

  repository  = data.github_repository.this.name
  secret_name = each.key
  value       = each.value
}

resource "github_dependabot_secret" "repository" {
  for_each = local.dependabot_secrets

  repository  = data.github_repository.this.name
  secret_name = each.key
  value       = each.value
}

resource "github_actions_variable" "repository" {
  for_each = local.repository_variables

  repository    = data.github_repository.this.name
  variable_name = each.key
  value         = each.value
}
