terraform {
  required_version = ">= 1.13.0"

  required_providers {
    # The BKK key's placeholder secret through the management plane (keyvault.tf), and binding the
    # managed certificate to the custom domain, which azurerm can't do (domain.tf).
    azapi = {
      source  = "azure/azapi"
      version = "~> 2.14.0"
    }
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 5.15.0"
    }
    time = {
      source  = "hashicorp/time"
      version = "~> 0.14.2"
    }
  }
}
