# Needs username and password (and totp_secret with two-factor) in the provider block.
variable "smtp_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "calagopus_session_settings" "panel" {
  app = {
    url                    = "https://panel.example.com"
    two_factor_requirement = "admins"
  }

  webauthn = {
    rp_id     = "panel.example.com"
    rp_origin = "https://panel.example.com"
  }

  mail = {
    type           = "smtp"
    host           = "smtp.example.com"
    port           = 587
    tls_mode       = "start_tls"
    username_wo    = "panel@example.com"
    password_wo    = var.smtp_password
    secret_version = 1
    from_address   = "panel@example.com"
    from_name      = "Example Games"
  }
}
