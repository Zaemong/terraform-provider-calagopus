data "calagopus_role" "admins" {
  name = "Admins"
}

# Users whose GitHub login is zaemong get the Admins role.
resource "calagopus_oauth_provider_mapping" "admins" {
  oauth_provider_uuid = calagopus_oauth_provider.github.id
  name                = "admins"
  matcher_json = jsonencode({
    type   = "field_equals"
    path   = "$.login"
    equals = "zaemong"
  })
  role = {
    role_uuid        = data.calagopus_role.admins.id
    revoke_unmatched = true
  }
}
