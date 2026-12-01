# GitHub Actions identities: user-assigned managed identities trusted through federated
# credentials, so no client secret exists anywhere. They live in the state resource group, out of
# reach of the apply identity's own Contributor scope. Neither has any Microsoft Graph permission:
# the app registration is the bootstrap's (signin.tf, ADR 0005).
#
# - plan: read-only, from the default branch (jobs without an environment: the plan before an
#   apply, the drift check) and from pull requests only in jobs of the `plan` environment, which
#   wait for a reviewer's approval. A branch's workflow without that approval can't sign in.
# - apply: deploys prod (jobs with `environment: prod`, default branch only).

locals {
  oidc_issuer   = "https://token.actions.githubusercontent.com"
  oidc_audience = ["api://AzureADTokenExchange"]

  plan_subjects = {
    environment-plan = "${local.github_subject}:environment:${local.plan_environment}"
    main             = "${local.github_subject}:ref:refs/heads/${data.github_repository.this.default_branch}"
  }

  # Role Based Access Control Administrator, limited by an ABAC condition: assign and remove only
  # Key Vault Secrets User (the app's identity reads the BKK key), and assign it only to service
  # principals (managed identities), never to users or groups.
  rbac_admin_condition = <<-EOT
    (
      (
        !(ActionMatches{'Microsoft.Authorization/roleAssignments/write'})
      )
      OR
      (
        @Request[Microsoft.Authorization/roleAssignments:RoleDefinitionId] ForAnyOfAnyValues:GuidEquals {${data.azurerm_role_definition.secrets_user.role_definition_id}}
        AND
        @Request[Microsoft.Authorization/roleAssignments:PrincipalType] ForAnyOfAnyValues:StringEqualsIgnoreCase {'ServicePrincipal'}
      )
    )
    AND
    (
      (
        !(ActionMatches{'Microsoft.Authorization/roleAssignments/delete'})
      )
      OR
      (
        @Resource[Microsoft.Authorization/roleAssignments:RoleDefinitionId] ForAnyOfAnyValues:GuidEquals {${data.azurerm_role_definition.secrets_user.role_definition_id}}
      )
    )
  EOT
}

data "azurerm_role_definition" "secrets_user" {
  name  = "Key Vault Secrets User"
  scope = "/subscriptions/${var.subscription_id}"
}

# Plan identity

resource "azurerm_user_assigned_identity" "plan" {
  name                = "id-${local.workload}-plan"
  resource_group_name = azurerm_resource_group.state.name
  location            = azurerm_resource_group.state.location
  tags                = local.shared_tags
}

resource "azurerm_federated_identity_credential" "plan" {
  for_each = local.plan_subjects

  name                      = "github-${each.key}"
  user_assigned_identity_id = azurerm_user_assigned_identity.plan.id
  issuer                    = local.oidc_issuer
  audience                  = local.oidc_audience
  subject                   = each.value
}

resource "azurerm_role_assignment" "plan_reader" {
  scope                = azurerm_resource_group.prod.id
  role_definition_name = "Reader"
  principal_id         = azurerm_user_assigned_identity.plan.principal_id
  principal_type       = "ServicePrincipal"
  description          = "Plan: read the prod resources."
}

# Plans run with -lock=false: reading the state needs no lease.
resource "azurerm_role_assignment" "plan_state" {
  scope                = azurerm_storage_container.state[local.environment].id
  role_definition_name = "Storage Blob Data Reader"
  principal_id         = azurerm_user_assigned_identity.plan.principal_id
  principal_type       = "ServicePrincipal"
  description          = "Plan: read the prod state."
}

resource "azurerm_role_assignment" "plan_state_key" {
  scope                = "${azurerm_key_vault.state.id}/keys/${azurerm_key_vault_key.state[local.environment].name}"
  role_definition_name = "Key Vault Crypto User"
  principal_id         = azurerm_user_assigned_identity.plan.principal_id
  principal_type       = "ServicePrincipal"
  description          = "Plan: decrypt the prod state, encrypt the plan file."
}

# azurerm reads a Container App's secrets (listSecrets) when it refreshes the app. infra/app keeps
# only a Key Vault reference there, so this reveals no secret value.
resource "azurerm_role_definition" "plan_container_app_secrets" {
  name        = "${local.workload}-plan-container-app-secrets-${var.name_suffix}"
  scope       = "/subscriptions/${var.subscription_id}"
  description = "hu-transit plan identity: refresh the Container App (its secrets are Key Vault references)."

  permissions {
    actions = ["Microsoft.App/containerApps/listSecrets/action"]
  }

  assignable_scopes = [azurerm_resource_group.prod.id]
}

resource "azurerm_role_assignment" "plan_container_app_secrets" {
  scope              = azurerm_resource_group.prod.id
  role_definition_id = azurerm_role_definition.plan_container_app_secrets.role_definition_resource_id
  principal_id       = azurerm_user_assigned_identity.plan.principal_id
  principal_type     = "ServicePrincipal"
  description        = "Plan: refresh the Container App."
}

# Apply identity

resource "azurerm_user_assigned_identity" "apply" {
  name                = "id-${local.workload}-apply-${local.environment}"
  resource_group_name = azurerm_resource_group.state.name
  location            = azurerm_resource_group.state.location
  tags                = local.prod_tags
}

resource "azurerm_federated_identity_credential" "apply" {
  name                      = "github-environment-${local.environment}"
  user_assigned_identity_id = azurerm_user_assigned_identity.apply.id
  issuer                    = local.oidc_issuer
  audience                  = local.oidc_audience
  subject                   = "${local.github_subject}:environment:${local.environment}"
}

resource "azurerm_role_assignment" "apply_contributor" {
  scope                = azurerm_resource_group.prod.id
  role_definition_name = "Contributor"
  principal_id         = azurerm_user_assigned_identity.apply.principal_id
  principal_type       = "ServicePrincipal"
  description          = "Apply: manage the prod resources."
}

resource "azurerm_role_assignment" "apply_rbac_admin" {
  scope                = azurerm_resource_group.prod.id
  role_definition_name = "Role Based Access Control Administrator"
  principal_id         = azurerm_user_assigned_identity.apply.principal_id
  principal_type       = "ServicePrincipal"
  condition            = local.rbac_admin_condition
  condition_version    = "2.0"
  description          = "Apply: let the app's managed identity read the Key Vault secrets."
}

resource "azurerm_role_assignment" "apply_state" {
  scope                = azurerm_storage_container.state[local.environment].id
  role_definition_name = "Storage Blob Data Contributor"
  principal_id         = azurerm_user_assigned_identity.apply.principal_id
  principal_type       = "ServicePrincipal"
  description          = "Apply: read, lock and write the prod state."
}

resource "azurerm_role_assignment" "apply_state_key" {
  scope                = "${azurerm_key_vault.state.id}/keys/${azurerm_key_vault_key.state[local.environment].name}"
  role_definition_name = "Key Vault Crypto User"
  principal_id         = azurerm_user_assigned_identity.apply.principal_id
  principal_type       = "ServicePrincipal"
  description          = "Apply: encrypt and decrypt the prod state and plan files."
}
