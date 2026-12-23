terraform {
  required_version = ">= 1.10"

  required_providers {
    hcloud = {
      source  = "hetznercloud/hcloud"
      version = "~> 1.72"
    }
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.30"
    }
  }

  # R2 works like S3, except for what's skipped.
  backend "s3" {
    bucket                      = var.state_bucket
    key                         = "planner.tfstate"
    region                      = "auto"
    endpoints                   = { s3 = "https://${var.cloudflare_account_id}.r2.cloudflarestorage.com" }
    use_lockfile                = true
    use_path_style              = true
    skip_credentials_validation = true
    skip_metadata_api_check     = true
    skip_region_validation      = true
    skip_requesting_account_id  = true
    skip_s3_checksum            = true
  }
}

# These read their tokens from HCLOUD_TOKEN and CLOUDFLARE_API_TOKEN.
provider "hcloud" {}
provider "cloudflare" {}

resource "hcloud_ssh_key" "admin" {
  name       = "planner"
  public_key = var.ssh_public_key
}

resource "hcloud_firewall" "planner" {
  name = "planner"

  rule {
    description = "SSH"
    direction   = "in"
    protocol    = "tcp"
    port        = "22"
    source_ips  = split(",", var.ssh_allowed_ips)
  }

  dynamic "rule" {
    for_each = [["tcp", "80"], ["tcp", "443"], ["udp", "443"]]
    content {
      description = "Website"
      direction   = "in"
      protocol    = rule.value[0]
      port        = rule.value[1]
      source_ips  = ["0.0.0.0/0", "::/0"]
    }
  }

  rule {
    description = "Ping"
    direction   = "in"
    protocol    = "icmp"
    source_ips  = ["0.0.0.0/0", "::/0"]
  }
}

# The addresses are separate from the server, so that a new one can have them.
resource "hcloud_primary_ip" "planner" {
  for_each = toset(["ipv4", "ipv6"])

  name              = "planner-${each.key}"
  type              = each.key
  location          = var.server_location
  auto_delete       = false
  delete_protection = true

  lifecycle {
    prevent_destroy = true
  }
}

resource "hcloud_server" "planner" {
  name         = "planner"
  server_type  = var.server_type
  location     = var.server_location
  image        = "ubuntu-24.04"
  ssh_keys     = [hcloud_ssh_key.admin.id]
  firewall_ids = [hcloud_firewall.planner.id]
  user_data    = file("${path.module}/cloud-init.yaml")

  # Keeps the disk's size when changing the type, so that it can be changed back.
  keep_disk = true

  # The database is on this server. Hetzner refuses to delete it too, even if
  # that's done on its website.
  delete_protection  = true
  rebuild_protection = true

  public_net {
    ipv4 = hcloud_primary_ip.planner["ipv4"].id
    ipv6 = hcloud_primary_ip.planner["ipv6"].id
  }

  lifecycle {
    prevent_destroy = true
    # Changing these would replace the server. They're for the next one.
    ignore_changes = [image, ssh_keys, user_data]
  }
}

# Cloudflare only does DNS here. If it were a proxy, plannerd would see its address
# instead of the client's, and limit how often everyone can log in together.
resource "cloudflare_dns_record" "planner" {
  for_each = {
    A    = hcloud_server.planner.ipv4_address
    AAAA = hcloud_server.planner.ipv6_address
  }

  zone_id = var.cloudflare_zone_id
  name    = var.domain
  type    = each.key
  content = each.value
  ttl     = 300
  proxied = false
}

resource "cloudflare_r2_bucket" "backups" {
  account_id = var.cloudflare_account_id
  name       = var.backup_bucket

  lifecycle {
    prevent_destroy = true
  }
}

output "addresses" {
  value = [hcloud_server.planner.ipv4_address, hcloud_server.planner.ipv6_address]
}
