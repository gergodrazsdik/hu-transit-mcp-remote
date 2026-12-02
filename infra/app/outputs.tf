output "app_name" {
  description = "The Container App, for the deploy workflow and the recipes."
  value       = azurerm_container_app.mcp.name
}

output "key_vault_name" {
  description = "The app's Key Vault, for just bkk-key."
  value       = azurerm_key_vault.app.name
}

output "resource_url" {
  description = "The MCP URL the server announces."
  value       = local.resource_url
}

# What dg-dns reads to write the custom domain's records (ADR 0002). Public by nature.
output "dg_dns" {
  description = "The entry dg-dns needs for this app: it reads the CNAME target and the asuid value from these resources."
  value = {
    resource_group = data.azurerm_resource_group.prod.name
    app            = azurerm_container_app.mcp.name
    environment    = azurerm_container_app_environment.main.name
    hostnames      = [trimsuffix(var.mcp_hostname, ".gergodrazsdik.com")]
  }
}
