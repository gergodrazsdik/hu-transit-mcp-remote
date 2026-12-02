# The custom domain (phase 5, ADR 0002), when var.custom_domain is on: dg-dns has the CNAME
# hu-transit.mcp to the app's generated hostname and the TXT asuid.hu-transit.mcp with its
# verification ID, read from this app's live resources. This project never writes DNS records.
#
# Container Apps needs this order: the records, then the hostname on the app (without a
# certificate), then the managed certificate, then the binding. azurerm does the hostname and the
# certificate; it can't bind a managed certificate (hashicorp/terraform-provider-azurerm#27362),
# so azapi does. The certificate renews by itself while the CNAME stays and DigiCert can reach the
# app (ADR 0003).

resource "azurerm_container_app_custom_domain" "mcp" {
  count = var.custom_domain ? 1 : 0

  name             = var.mcp_hostname
  container_app_id = azurerm_container_app.mcp.id

  lifecycle {
    ignore_changes = [certificate_binding_type, container_app_environment_certificate_id]
  }
}

resource "azurerm_container_app_environment_managed_certificate" "mcp" {
  count = var.custom_domain ? 1 : 0

  name                         = "cert-${replace(var.mcp_hostname, ".", "-")}"
  container_app_environment_id = azurerm_container_app_environment.main.id
  subject_name                 = var.mcp_hostname
  domain_control_validation    = "CNAME"
  tags                         = local.tags

  depends_on = [azurerm_container_app_custom_domain.mcp]
}

# Binds the certificate: azapi reads the app, merges this in (custom domains matched by name) and
# writes it back. Removing the domain later means removing this binding first: a bound
# certificate can't be deleted.
resource "azapi_update_resource" "custom_domain_binding" {
  count = var.custom_domain ? 1 : 0

  type        = "Microsoft.App/containerApps@2025-07-01"
  resource_id = azurerm_container_app.mcp.id

  body = {
    properties = {
      configuration = {
        ingress = {
          customDomains = [{
            name          = var.mcp_hostname
            bindingType   = "SniEnabled"
            certificateId = azurerm_container_app_environment_managed_certificate.mcp[0].id
          }]
        }
      }
    }
  }
}
