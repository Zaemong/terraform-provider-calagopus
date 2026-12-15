resource "calagopus_node_mount" "srv02_maps" {
  node_uuid  = calagopus_node.srv02.id
  mount_uuid = calagopus_mount.maps.id
}
