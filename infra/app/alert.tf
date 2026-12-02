# The request alert (brief, "Flood and cost protection"): a mail when the app serves more requests
# in an hour than one person's use explains. The allowlist and sign-in keep strangers out; this
# catches the rest (a client stuck in a loop, a leaked token). It mails the subscription's Owners
# through an Azure Resource Manager role receiver, so no address sits in the code or the state.
# About $0.10 a month. On an alert: look at the requests (`az containerapp logs show`), and use
# `just disable` if they don't stop.

resource "azurerm_monitor_action_group" "owners" {
  name                = "ag-${local.workload}-prod-owners"
  resource_group_name = data.azurerm_resource_group.prod.name
  short_name          = "hutransit"
  tags                = local.tags

  arm_role_receiver {
    name                    = "subscription-owners"
    role_id                 = "8e3af657-a8ff-443c-a75c-2fe8c4bcb635" # Owner
    use_common_alert_schema = true
  }
}

resource "azurerm_monitor_metric_alert" "requests" {
  name                = "alert-${local.workload}-prod-requests"
  resource_group_name = data.azurerm_resource_group.prod.name
  scopes              = [azurerm_container_app.mcp.id]
  description         = "More than ${var.alert_requests_per_hour} requests in an hour: more than one person's use explains."
  severity            = 2
  frequency           = "PT15M"
  window_size         = "PT1H"
  auto_mitigate       = true
  tags                = local.tags

  criteria {
    metric_namespace = "Microsoft.App/containerApps"
    metric_name      = "Requests"
    aggregation      = "Total"
    operator         = "GreaterThan"
    threshold        = var.alert_requests_per_hour
  }

  action {
    action_group_id = azurerm_monitor_action_group.owners.id
  }
}
