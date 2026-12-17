terraform {
  required_providers {
    casperlab = {
      source  = "casperlab/casperlab"
      version = "1.0.0"
    }
  }
}

provider "casperlab" {}

data "casperlab_vps" "all" {}
data "casperlab_services" "all" {}
data "casperlab_domains" "all" {}

output "inventory_counts" {
  value = {
    vps      = length(data.casperlab_vps.all.items)
    services = length(data.casperlab_services.all.items)
    domains  = length(data.casperlab_domains.all.items)
  }
}
