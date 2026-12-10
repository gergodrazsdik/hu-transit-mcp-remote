# Sign-in (ADR 0005, ADR 0006): the Entra app registrations, made here because assigning users
# needs the runner's directory rights. The CI identities get no Microsoft Graph permission at all;
# infra/app only reads the API's client ID from a GitHub secret.
#
# Two registrations, because Entra refuses to refresh a token an app requests for itself unless
# the resource is named by its client ID (AADSTS90009), and Claude names it by the MCP URL:
#
# - The API (hu-transit-mcp): the MCP URL as Application ID URI, which Claude sends as the resource
#   parameter (its domain must be a verified custom domain of the tenant); v2 access tokens, so
#   aud is this registration's client ID (ENTRA_CLIENT_ID); one delegated scope, mcp.access.
# - The client (hu-transit-mcp-claude): Claude's own OAuth client, a public client (mobile and
#   desktop platform) with PKCE and no secret, pre-authorized for mcp.access so nobody is asked to
#   consent to it. Its client ID goes into the connector (just client-id).
#
# Assignment required on both: only the users assigned below sign in to the client or get tokens
# for the API. The server checks their object IDs again (ALLOWED_OIDS).

locals {
  # Stable IDs for the scope, derived instead of random so they need no extra provider.
  scope_id = uuidv5("url", "https://${var.mcp_hostname}/scopes/mcp.access")

  # The default access role, for assigning users to an app that defines no app roles.
  default_access_role = "00000000-0000-0000-0000-000000000000"
}

# The API: what the tokens are for.
resource "azuread_application" "mcp" {
  display_name     = "hu-transit-mcp"
  description      = "The hu-transit MCP server (${var.mcp_hostname}): the API Claude's access tokens are for."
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

# The client: what Claude signs in with.
resource "azuread_application" "claude" {
  display_name     = "hu-transit-mcp-claude"
  description      = "Claude's OAuth client for the hu-transit MCP server (${var.mcp_hostname})."
  sign_in_audience = "AzureADMyOrg"
  owners           = [data.azurerm_client_config.current.object_id]

  public_client {
    redirect_uris = ["https://claude.ai/api/mcp/auth_callback"]
  }

  required_resource_access {
    resource_app_id = azuread_application.mcp.client_id

    resource_access {
      id   = local.scope_id
      type = "Scope"
    }
  }
}

resource "azuread_service_principal" "claude" {
  client_id                    = azuread_application.claude.client_id
  app_role_assignment_required = true
  owners                       = [data.azurerm_client_config.current.object_id]
}

resource "azuread_app_role_assignment" "claude_user" {
  for_each = local.allowed_users

  app_role_id         = local.default_access_role
  principal_object_id = each.key
  resource_object_id  = azuread_service_principal.claude.object_id
}

# The API trusts the client with its scope: no consent prompt for mcp.access.
resource "azuread_application_pre_authorized" "claude" {
  application_id       = azuread_application.mcp.id
  authorized_client_id = azuread_application.claude.client_id
  permission_ids       = [local.scope_id]
}
