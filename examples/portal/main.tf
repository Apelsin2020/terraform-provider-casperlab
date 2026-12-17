terraform {
  required_providers {
    casperlab = {
      source  = "casperlab/casperlab"
      version = "1.0.0"
    }
  }
}

variable "domain_id" { type = number }
variable "service_id" { type = number }

resource "casperlab_domain_forward" "www" {
  domain_id  = var.domain_id
  target_url = "https://example.org/"
  code       = 302
}

resource "casperlab_service_monitor" "site" {
  service_id       = var.service_id
  url              = "https://example.org/"
  interval_minutes = 5
  paused           = false
}
