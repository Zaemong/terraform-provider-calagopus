data "calagopus_node" "srv02" {
  name = "srv02"
}

# Ports 49152 to 49161 on every address of the node.
resource "calagopus_node_allocations" "minecraft" {
  node_uuid = data.calagopus_node.srv02.id
  ip        = "0.0.0.0"
  ip_alias  = "mc.example.com"
  ports     = toset(range(49152, 49162))
}

output "first_allocation" {
  value = calagopus_node_allocations.minecraft.allocations["49152"]
}
