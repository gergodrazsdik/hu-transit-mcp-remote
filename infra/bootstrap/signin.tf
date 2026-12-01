# Sign-in (ADR 0005): the Entra app registration Claude signs in with, made here because assigning
# users to it needs the runner's directory rights. The CI identities get no Microsoft Graph
# permission at all; infra/app only reads the client ID from a GitHub secret.
#
# - Single tenant, v2 access tokens (aud is the client ID), one delegated scope.
# - Application ID URI: the MCP URL, which Claude sends as the resource parameter; its domain must
#   be a verified custom domain of the tenant.
# - A public client (mobile and desktop platform): Claude's own OAuth client with PKCE and no
#   secret. If Entra won't redeem the code without one, the sign-in spike (phase 6) switches to
#   a web platform redirect and a secret.
# - Assignment required: only the users assigned below get tokens. The server checks their object
#   IDs again (ALLOWED_OIDS).

locals {
  # Stable IDs for the scope, derived instead of random so they need no extra provider.
  scope_id = uuidv5("url", "https://${var.mcp_hostname}/scopes/mcp.access")

  # The default access role, for assigning users to an app that defines no app roles.
  default_access_role = "00000000-0000-0000-0000-000000000000"
}

resource "azuread_application" "mcp" {
  display_name     = "hu-transit-mcp"
  description      = "Sign-in for the hu-transit MCP server (${var.mcp_hostname}), used by Claude."
  sign_in_audience = "AzureADMyOrg"
  identifier_uris  = [local.mcp_resource_url]
  owners           = [data.azurerm_client_config.current.object_id]

  api {
    requested_access_token_version = 2

    oauth2_permission_scope {
      id                         = local.scope_id
      value                      = "mcp.access"
      type                       = "User"
      enabled                    = true
      admin_consent_display_name = "Use the hu-transit MCP tools"
      admin_consent_description  = "Lets Claude call the hu-transit MCP server's public transport tools as the signed-in user."
      user_consent_display_name  = "Use the hu-transit MCP tools"
      user_consent_description   = "Lets Claude look up Budapest and Hungarian public transport for you."
    }
  }

  public_client {
    redirect_uris = ["https://claude.ai/api/mcp/auth_callback"]
  }
}

resource "azuread_service_principal" "mcp" {
  client_id                    = azuread_application.mcp.client_id
  app_role_assignment_required = true
  owners                       = [data.azurerm_client_config.current.object_id]
}

resource "azuread_app_role_assignment" "user" {
  for_each = local.allowed_users

  app_role_id         = local.default_access_role
  principal_object_id = each.key
  resource_object_id  = azuread_service_principal.mcp.object_id
}
