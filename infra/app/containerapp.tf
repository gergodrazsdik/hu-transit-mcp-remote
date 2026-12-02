# The MCP server: 0 to 1 replica of the smallest size, reachable only from Anthropic's outbound
# ranges and DigiCert's validation addresses (ADR 0003).

resource "azurerm_container_app" "mcp" {
  name                         = local.app_name
  resource_group_name          = data.azurerm_resource_group.prod.name
  container_app_environment_id = azurerm_container_app_environment.main.id
  revision_mode                = "Single"
  workload_profile_name        = "Consumption" # the environment's built-in profile, as Azure reports it
  tags                         = local.tags

  identity {
    type         = "UserAssigned"
    identity_ids = [azurerm_user_assigned_identity.app.id]
  }

  ingress {
    external_enabled           = true
    target_port                = 8080
    transport                  = "auto"
    allow_insecure_connections = false

    traffic_weight {
      latest_revision = true
      percentage      = 100
    }

    dynamic "ip_security_restriction" {
      for_each = { for i, cidr in var.anthropic_cidrs : "anthropic-${i + 1}" => cidr }

      content {
        name             = ip_security_restriction.key
        description      = "Anthropic outbound (Claude connectors)"
        action           = "Allow"
        ip_address_range = ip_security_restriction.value
      }
    }

    dynamic "ip_security_restriction" {
      for_each = { for i, ip in var.certificate_validation_ips : "digicert-${i + 1}" => ip }

      content {
        name             = ip_security_restriction.key
        description      = "DigiCert domain validation (managed certificate)"
        action           = "Allow"
        ip_address_range = "${ip_security_restriction.value}/32"
      }
    }
  }

  secret {
    name                = "bkk-api-key"
    key_vault_secret_id = "${azurerm_key_vault.app.vault_uri}secrets/${azapi_resource.bkk_key.name}"
    identity            = azurerm_user_assigned_identity.app.id
  }

  template {
    min_replicas               = 0
    max_replicas               = 1
    cooldown_period_in_seconds = var.cooldown_seconds

    http_scale_rule {
      name                = "http"
      concurrent_requests = "10"
    }

    # A cold start takes about 20 s, longer than Claude waits for a connector, so one replica
    # stays up during the day (KEDA's cron scaler; the higher of the two rules wins). At night
    # the app scales to zero and the first call after a quiet spell fails once.
    dynamic "custom_scale_rule" {
      for_each = var.warm_hours == null ? [] : [var.warm_hours]

      content {
        name             = "warm-hours"
        custom_rule_type = "cron"
        metadata = {
          timezone        = "Europe/Budapest"
          start           = custom_scale_rule.value.start
          end             = custom_scale_rule.value.end
          desiredReplicas = "1"
        }
      }
    }

    container {
      name   = "mcp"
      image  = var.image
      cpu    = 0.25
      memory = "0.5Gi"

      env {
        name        = "BKK_API_KEY"
        secret_name = "bkk-api-key"
      }

      env {
        name  = "MCP_RESOURCE_URL"
        value = local.resource_url
      }

      env {
        name  = "ENTRA_TENANT_ID"
        value = var.entra_tenant_id
      }

      env {
        name  = "ENTRA_CLIENT_ID"
        value = var.entra_client_id
      }

      env {
        name  = "ALLOWED_OIDS"
        value = var.allowed_oids
      }

      # The server starts in milliseconds: probe often, so a cold start serves sooner.
      startup_probe {
        transport               = "HTTP"
        port                    = 8080
        path                    = "/healthz"
        interval_seconds        = 1
        failure_count_threshold = 30
      }

      liveness_probe {
        transport               = "HTTP"
        port                    = 8080
        path                    = "/healthz"
        interval_seconds        = 30
        failure_count_threshold = 3
      }

      readiness_probe {
        transport               = "HTTP"
        port                    = 8080
        path                    = "/healthz"
        interval_seconds        = 5
        failure_count_threshold = 3
        success_count_threshold = 1
      }
    }
  }

  lifecycle {
    ignore_changes = [template[0].container[0].image]
  }

  depends_on = [time_sleep.app_secrets]
}
