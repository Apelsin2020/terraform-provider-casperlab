terraform {
  required_providers {
    casperlab = {
      source  = "casperlab/casperlab"
      version = "1.0.0"
    }
  }
}

provider "casperlab" {}

variable "domain_id" {
  type        = number
  description = "Numeric ID of a test domain with managed DNS."
}

resource "casperlab_dns_record" "demo" {
  domain_id = var.domain_id
  type      = "A"
  subdomain = "tf-demo"
  content   = "192.0.2.10"
}
