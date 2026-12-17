terraform {
  required_providers {
    casperlab = {
      source  = "casperlab/casperlab"
      version = "1.0.0"
    }
  }
}

variable "service_id" { type = number }
variable "domain" { type = string }
variable "repo_url" { type = string }

resource "casperlab_hosting_git" "site" {
  service_id = var.service_id
  domain     = var.domain
  repo_url   = var.repo_url
  branch     = "main"
  composer   = false
}

resource "casperlab_hosting_mail_protection" "mail" {
  service_id = var.service_id
  domain     = var.domain
  antispam   = true
  antivirus  = true
}
