resource "calagopus_mount" "maps" {
  name        = "Shared maps"
  description = "Read-only map files shared by all Minecraft servers"
  source      = "/srv/shared/maps"
  target      = "/home/container/maps"
  read_only   = true
}
