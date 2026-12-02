# The subscription and credentials come from the ARM_* environment (CI: ARM_USE_OIDC with the plan
# or apply identity) or the Azure CLI. The bootstrap registered the resource providers.
provider "azurerm" {
  resource_providers_to_register = []

  features {
    key_vault {
      purge_soft_delete_on_destroy    = false
      recover_soft_deleted_key_vaults = true
    }

    resource_group {
      prevent_deletion_if_contains_resources = true
    }
  }
}

provider "azapi" {}
