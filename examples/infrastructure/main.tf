terraform {
  required_providers {
    casperlab = {
      source  = "casperlab/casperlab"
      version = "1.0.0"
    }
  }
}

variable "vm_id" { type = number }
variable "buy_extras" {
  type    = bool
  default = false
}

resource "casperlab_alerts" "monitor" {
  vm_id          = var.vm_id
  cpu            = 90
  mem            = 90
  disk           = 85
  down           = true
  cooldown_hours = 12
}

resource "casperlab_disk" "data" {
  count   = var.buy_extras ? 1 : 0
  vm_id   = var.vm_id
  size_gb = 20
}

resource "casperlab_ipv4" "extra" {
  count = var.buy_extras ? 1 : 0
  vm_id = var.vm_id
}

resource "casperlab_offsite" "copies" {
  count   = var.buy_extras ? 1 : 0
  vm_id   = var.vm_id
  enabled = true
}
