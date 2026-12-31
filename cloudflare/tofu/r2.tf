terraform {
  required_version = ">= 1.10"

  required_providers {
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.29"
    }
  }
}

variable "account_id" {
  type = string
}

variable "bucket_name" {
  type = string
}

resource "cloudflare_r2_bucket" "releases" {
  account_id = var.account_id
  name       = var.bucket_name
}
