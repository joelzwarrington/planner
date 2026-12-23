# infra.sh sets these from .env, which .env.example describes.

variable "domain" {
  type = string
}

variable "server_type" {
  type = string
}

variable "server_location" {
  type = string
}

variable "ssh_public_key" {
  type = string
}

variable "ssh_allowed_ips" {
  type = string
}

variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "state_bucket" {
  type = string
}

variable "backup_bucket" {
  type = string
}
