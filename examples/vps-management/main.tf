terraform {
  required_providers {
    casperlab = {
      source  = "casperlab/casperlab"
      version = "1.0.0"
    }
  }
}

variable "vm_id" { type = number }
variable "create_paid_template" {
  type    = bool
  default = false
}

resource "casperlab_image" "template" {
  count = var.create_paid_template ? 1 : 0
  vm_id = var.vm_id
  name  = "before-upgrade"
}

resource "casperlab_user_data" "config" {
  vm_id     = var.vm_id
  user_data = <<-CLOUD
    #cloud-config
    timezone: UTC
  CLOUD
}
