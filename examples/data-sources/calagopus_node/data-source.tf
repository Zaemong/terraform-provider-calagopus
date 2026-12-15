data "calagopus_node" "srv02" {
  name = "srv02"
}

output "node_url" {
  value = data.calagopus_node.srv02.url
}
