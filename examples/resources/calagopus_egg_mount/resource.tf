resource "calagopus_egg_mount" "paper_maps" {
  nest_uuid  = calagopus_egg.paper.nest_uuid
  egg_uuid   = calagopus_egg.paper.id
  mount_uuid = calagopus_mount.maps.id
}
