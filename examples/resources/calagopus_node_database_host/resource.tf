resource "calagopus_node_database_host" "srv02" {
  node_uuid          = calagopus_node.srv02.id
  database_host_uuid = calagopus_database_host.mariadb.id
}
