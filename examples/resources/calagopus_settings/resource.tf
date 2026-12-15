# Only the attributes you set are managed. The others keep whatever the panel has.
variable "turnstile_secret" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "calagopus_settings" "panel" {
  app = {
    name                 = "Example Games"
    registration_enabled = false
  }

  server = {
    max_subuser_count = 10
    trash = {
      retention_seconds = 7 * 24 * 3600
      usage_threshold   = 90
    }
  }

  ratelimits = {
    limits = {
      client = { hits = 360, window_seconds = 30 }
    }
    exempt_ips = ["10.0.0.0/8"]
  }

  # Secrets are write-only. Change secret_version to send them again after a rotation.
  captcha = {
    type           = "turnstile"
    site_key       = "0x4AAAAAAA..."
    secret_key_wo  = var.turnstile_secret
    secret_version = 1
  }
}
