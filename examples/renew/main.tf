terraform {
  required_providers {
    casperlab = {
      source  = "casperlab/casperlab"
      version = "1.0.0"
    }
  }
}

variable "service_id" {
  type = number
}

variable "enabled" {
  type = bool
}

resource "casperlab_service_auto_renew" "example" {
  service_id = var.service_id
  enabled    = var.enabled
}
