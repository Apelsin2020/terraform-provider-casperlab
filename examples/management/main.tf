terraform {
  required_providers {
    casperlab = {
      source  = "casperlab/casperlab"
      version = "1.0.0"
    }
  }
}

variable "vm_id" { type = number }

resource "casperlab_backup_settings" "daily" {
  vm_id    = var.vm_id
  enabled  = true
  schedule = "daily"
}

resource "casperlab_snapshot" "before" {
  vm_id = var.vm_id
  name  = "before"
}
