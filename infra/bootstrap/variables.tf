variable "subscription_id" {
  description = "Azure subscription to deploy into."
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^[0-9a-fA-F-]{36}$", var.subscription_id))
    error_message = "subscription_id must be a subscription GUID."
  }
}

variable "location" {
  description = "Azure region for everything: the state, the identities and the app's resource group (for example polandcentral). Container Apps environments are limited per region and subscription: check Portal, Quotas, Container Apps for room for one more."
  type        = string
  nullable    = false
}

variable "name_suffix" {
  description = "Short suffix that makes the state storage account and Key Vault names globally unique: 3-6 lowercase letters or digits. Changing it replaces both."
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^[a-z0-9]{3,6}$", var.name_suffix))
    error_message = "name_suffix must be 3-6 lowercase letters or digits."
  }
}

variable "github_owner" {
  description = "GitHub user or organisation that owns the repository."
  type        = string
  nullable    = false
}

variable "github_repository" {
  description = "Repository name, without the owner."
  type        = string
  nullable    = false
}

variable "reviewers" {
  description = "GitHub logins that approve prod deployments and pull request plans (at least one)."
  type        = list(string)
  nullable    = false

  validation {
    condition     = length(var.reviewers) > 0
    error_message = "Give at least one reviewer."
  }
}

variable "mcp_hostname" {
  description = "The MCP server's public hostname (for example hu-transit.mcp.example.com). Its domain must be a verified custom domain of the tenant: the Application ID URI https://<hostname>/mcp needs it."
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z]{2,63}$", var.mcp_hostname))
    error_message = "mcp_hostname must be a lowercase hostname such as hu-transit.mcp.example.com."
  }
}

variable "allowed_user_object_ids" {
  description = "Object IDs of users who may sign in besides the bootstrap runner (usually none)."
  type        = list(string)
  default     = []
  nullable    = false

  validation {
    condition     = alltrue([for id in var.allowed_user_object_ids : can(regex("^[0-9a-f-]{36}$", id))])
    error_message = "Each entry must be a user's object ID (a lowercase GUID)."
  }
}

variable "budget_amount" {
  description = "Monthly budget of the app's resource group, in the subscription's billing currency. The app costs about 4.30 a month with the warm hours (README), so 8 leaves room without a monthly 80% alert."
  type        = number
  default     = 8
  nullable    = false
}

variable "budget_contact_emails" {
  description = "Addresses that receive the budget alerts (80% of the budget spent, 100% forecast)."
  type        = list(string)
  nullable    = false

  validation {
    condition     = length(var.budget_contact_emails) > 0
    error_message = "Give at least one budget contact address."
  }
}
