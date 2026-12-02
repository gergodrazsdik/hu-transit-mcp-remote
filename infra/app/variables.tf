# Backend and encryption (backend.tf): the bootstrap's repository variables.

variable "state_resource_group" {
  description = "Resource group of the state storage account (TF_STATE_RESOURCE_GROUP)."
  type        = string
  nullable    = false
}

variable "state_storage_account" {
  description = "State storage account (TF_STATE_STORAGE_ACCOUNT)."
  type        = string
  nullable    = false
}

variable "state_key_vault_uri" {
  description = "Key Vault with the state encryption keys (TF_STATE_KEY_VAULT_URI)."
  type        = string
  nullable    = false
}

variable "use_oidc" {
  description = "The state key provider signs in with GitHub's OIDC token (CI) instead of the Azure CLI."
  type        = bool
  default     = false
  nullable    = false
}

# The app

variable "image" {
  description = "The image the Container App starts with when it's created. Deploys change it afterwards (the image workflow), and OpenTofu ignores it from then on."
  type        = string
  nullable    = false
}

variable "mcp_hostname" {
  description = "The public hostname (MCP_HOSTNAME), whose https://<hostname>/mcp is the app registration's Application ID URI."
  type        = string
  nullable    = false
}

variable "custom_domain" {
  description = "Bind mcp_hostname to the app with a managed certificate (CUSTOM_DOMAIN). Only once dg-dns has the CNAME and asuid records (ADR 0002); until then the app runs on its generated hostname."
  type        = bool
  default     = false
  nullable    = false
}

variable "entra_tenant_id" {
  description = "The Entra tenant (AZURE_TENANT_ID)."
  type        = string
  nullable    = false
}

variable "entra_client_id" {
  description = "The app registration's client ID (ENTRA_CLIENT_ID, from the bootstrap)."
  type        = string
  nullable    = false
}

variable "allowed_oids" {
  description = "Comma-separated object IDs of the users who may call the tools (ALLOWED_OIDS, from the bootstrap)."
  type        = string
  nullable    = false

  validation {
    condition     = trimspace(var.allowed_oids) != ""
    error_message = "allowed_oids can't be empty: the server refuses to start without it."
  }
}

# Network (ADR 0003)

variable "anthropic_cidrs" {
  description = "Anthropic's outbound ranges for MCP calls (https://platform.claude.com/docs/en/api/ip-addresses)."
  type        = list(string)
  default     = ["160.79.104.0/21", "153.61.208.0/20"]
  nullable    = false
}

variable "certificate_validation_ips" {
  description = "DigiCert's domain validation addresses (https://knowledge.digicert.com/alerts/ip-address-domain-validation, as of 2026-05-06): the managed certificate is issued and renewed only if they can reach the app."
  type        = list(string)
  default = [
    "52.78.185.62", "52.197.215.146", "216.168.249.9", "216.168.240.4", "216.168.247.9", "202.65.16.4",
    "54.185.245.130", "13.58.90.0", "52.17.48.104", "18.193.239.14", "54.227.165.213", "54.241.89.140",
  ]
  nullable = false
}

# Cost

variable "cooldown_seconds" {
  description = "How long the last replica stays up after the last request before scaling to zero."
  type        = number
  default     = 120
  nullable    = false
}

variable "warm_hours" {
  description = "Cron expressions (Budapest time) for when one replica stays up, so calls don't wait for a cold start; null scales to zero all day. Costs about $2.5-4 a month for 07:00-23:00."
  type = object({
    start = string
    end   = string
  })
  default = {
    start = "0 7 * * *"
    end   = "0 23 * * *"
  }
}

variable "alert_requests_per_hour" {
  description = "Requests in an hour above which the request alert mails the subscription's Owners. A conversation with a few tool calls makes a few dozen."
  type        = number
  default     = 300
  nullable    = false
}

variable "logs" {
  description = "Send console and system logs to a Log Analytics workspace (0.05 GB daily cap, 30 days). Off: only the live console stream (az containerapp logs show)."
  type        = bool
  default     = false
  nullable    = false
}
