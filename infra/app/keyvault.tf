# The app's Key Vault: one secret, the BKK key. OpenTofu makes the vault and a placeholder secret
# through the management plane, never the key itself: `just bkk-key` (maintainer) stores it as a
# new version from `pass`. A management-plane read never returns a secret's value, so neither the
# plan identity nor the state ever holds the key.

resource "azurerm_key_vault" "app" {
  # Container Apps on the consumption plan without a VNet reaches Key Vault over its public
  # endpoint; every read needs an Entra ID role.
  #checkov:skip=CKV_AZURE_189:Public network access is needed by the Container App without a VNet; RBAC only.
  #checkov:skip=CKV_AZURE_109:No firewall rules; see CKV_AZURE_189.
  #checkov:skip=CKV2_AZURE_32:No VNet or private endpoints; see CKV_AZURE_189.
  name                       = "kv-${local.workload}-prod-${substr(sha1(data.azurerm_resource_group.prod.id), 0, 6)}" # 24 characters
  resource_group_name        = data.azurerm_resource_group.prod.name
  location                   = data.azurerm_resource_group.prod.location
  tenant_id                  = var.entra_tenant_id
  sku_name                   = "standard"
  rbac_authorization_enabled = true
  purge_protection_enabled   = true
  soft_delete_retention_days = 7
  tags                       = local.tags

  # Purge protection keeps its name taken for a week after a delete.
  lifecycle {
    prevent_destroy = true
  }
}

resource "azapi_resource" "bkk_key" {
  #checkov:skip=CKV_AZURE_41:No expiry: the BKK key doesn't expire; it's rotated by hand (just bkk-key).
  #checkov:skip=CKV_AZURE_114:A plain API key, not a typed credential.
  type      = "Microsoft.KeyVault/vaults/secrets@2024-11-01"
  name      = "bkk-api-key"
  parent_id = azurerm_key_vault.app.id

  body = {
    properties = {
      value       = "unset" # replaced by `just bkk-key`
      contentType = "text/plain"
    }
  }

  # Created once, never updated: any update sends the placeholder again, overwriting the real key
  # (`az keyvault secret set --file` adds a `file-encoding` tag, and removing it was such an update).
  lifecycle {
    ignore_changes = all
  }
}

resource "azurerm_role_assignment" "app_secrets" {
  scope                = azurerm_key_vault.app.id
  role_definition_name = "Key Vault Secrets User"
  principal_id         = azurerm_user_assigned_identity.app.principal_id
  principal_type       = "ServicePrincipal"
  description          = "The MCP server reads the BKK key."
}

# A new role assignment takes a while to reach the Key Vault data plane; the Container App's first
# revision fails if it can't read its secret.
resource "time_sleep" "app_secrets" {
  create_duration = "90s"

  depends_on = [azurerm_role_assignment.app_secrets]
}
