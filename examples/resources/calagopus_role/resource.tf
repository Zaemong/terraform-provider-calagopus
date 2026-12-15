# The API key must hold every permission listed here.
resource "calagopus_role" "support" {
  name               = "Support"
  description        = "Can look at nodes and servers"
  require_two_factor = true
  admin_permissions  = ["nodes.read", "servers.read"]
  server_permissions = ["control.read-console"]
}
