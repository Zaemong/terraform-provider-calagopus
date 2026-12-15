resource "calagopus_server_mount" "survival_maps" {
  server_uuid = calagopus_server.survival.id
  mount_uuid  = calagopus_mount.maps.id

  # The panel adds the mount only after the server's node and egg allow it.
  depends_on = [
    calagopus_node_mount.srv02_maps,
    calagopus_egg_mount.paper_maps,
  ]
}
