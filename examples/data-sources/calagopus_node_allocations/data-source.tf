data "calagopus_node" "srv02" {
  name = "srv02"
}

data "calagopus_node_allocations" "srv02" {
  node_uuid = data.calagopus_node.srv02.id
  ip        = "0.0.0.0"
}

output "free_ports" {
  value = [for a in data.calagopus_node_allocations.srv02.allocations : a.port if a.server_uuid == null]
}
