variable "github_client_secret" {
  type      = string
  sensitive = true
}

resource "calagopus_oauth_provider" "github" {
  name             = "GitHub"
  icon             = "fontawesome:brands:github"
  client_id        = "Iv1.0123456789abcdef"
  client_secret_wo = var.github_client_secret
  # Change this after rotating the secret, to send it again.
  client_secret_version = 1

  auth_url        = "https://github.com/login/oauth/authorize"
  token_url       = "https://github.com/login/oauth/access_token"
  info_url        = "https://api.github.com/user"
  scopes          = ["read:user", "user:email"]
  identifier_path = "$.id"
  email_path      = "$.email"
  username_path   = "$.login"
}
