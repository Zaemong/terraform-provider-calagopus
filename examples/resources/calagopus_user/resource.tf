variable "alice_password" {
  type      = string
  sensitive = true
}

# Made with the API key.
resource "calagopus_user" "alice" {
  username    = "alice"
  email       = "alice@example.com"
  name_first  = "Alice"
  language    = "ja"
  password_wo = var.alice_password
}

# admin and role_uuid need username, password and totp_secret in the provider block.
resource "calagopus_user" "bob" {
  username = "bob"
  email    = "bob@example.com"
  admin    = true
}
