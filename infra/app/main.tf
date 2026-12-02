locals {
  workload = "hutransit"

  tags = {
    workload    = local.workload
    environment = "prod"
    managed-by  = "opentofu"
  }

  app_name = "ca-${local.workload}"

  # The MCP endpoint the server announces in its metadata: the custom domain once it's bound,
  # the generated hostname before (sign-in only works on the custom domain: it's the Application
  # ID URI).
  resource_url = var.custom_domain ? "https://${var.mcp_hostname}/mcp" : "https://${local.app_name}.${azurerm_container_app_environment.main.default_domain}/mcp"
}

# Made by the bootstrap, with the budget and the identities' roles.
data "azurerm_resource_group" "prod" {
  name = "rg-${local.workload}-prod"
}

resource "azurerm_log_analytics_workspace" "logs" {
  count = var.logs ? 1 : 0

  name                = "log-${local.workload}-prod"
  resource_group_name = data.azurerm_resource_group.prod.name
  location            = data.azurerm_resource_group.prod.location
  sku                 = "PerGB2018"
  retention_in_days   = 30
  daily_quota_gb      = 0.05
  tags                = local.tags
}

# Consumption only: no workload profiles, nothing billed while the app is at zero.
resource "azurerm_container_app_environment" "main" {
  name                       = "cae-${local.workload}-prod"
  resource_group_name        = data.azurerm_resource_group.prod.name
  location                   = data.azurerm_resource_group.prod.location
  logs_destination           = var.logs ? "log-analytics" : null
  log_analytics_workspace_id = var.logs ? azurerm_log_analytics_workspace.logs[0].id : null
  tags                       = local.tags

  # Azure gives every new environment this built-in profile; left out, each plan removes it.
  workload_profile {
    name                  = "Consumption"
    workload_profile_type = "Consumption"
  }
}

# The app's own identity: reads the BKK key from the Key Vault.
resource "azurerm_user_assigned_identity" "app" {
  name                = "id-${local.workload}-app"
  resource_group_name = data.azurerm_resource_group.prod.name
  location            = data.azurerm_resource_group.prod.location
  tags                = local.tags
}
