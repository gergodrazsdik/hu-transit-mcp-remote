output "state_resource_group_name" {
  description = "Resource group of the state storage, Key Vault and identities."
  value       = azurerm_resource_group.state.name
}

output "state_storage_account_name" {
  description = "Storage account with one state container per state (bootstrap, prod)."
  value       = azurerm_storage_account.state.name
}

output "state_key_vault_uri" {
  description = "Key Vault with one state encryption key per state."
  value       = local.state_key_vault_uri
}

output "app_resource_group_name" {
  description = "The resource group infra/app deploys into."
  value       = azurerm_resource_group.prod.name
}

output "mcp_resource_url" {
  description = "The MCP URL: Claude's resource value and the API registration's Application ID URI."
  value       = local.mcp_resource_url
}

output "entra_client_id" {
  description = "The API registration's client ID: the access tokens' audience (ENTRA_CLIENT_ID)."
  value       = azuread_application.mcp.client_id
}

output "claude_client_id" {
  description = "The client registration's client ID, for Claude's connector (\"Use your own OAuth client\")."
  value       = azuread_application.claude.client_id
}

output "github_oidc_subject" {
  description = "Subject prefix the federated credentials trust."
  value       = local.github_subject
}
