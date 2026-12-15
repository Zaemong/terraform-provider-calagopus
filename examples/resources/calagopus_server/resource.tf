data "calagopus_node" "srv02" {
  name = "srv02"
}

data "calagopus_user" "owner" {
  username = "zaemon"
}

data "calagopus_nest" "minecraft" {
  name = "Minecraft"
}

data "calagopus_egg" "paper" {
  nest_uuid = data.calagopus_nest.minecraft.id
  name      = "Paper"
}

resource "calagopus_node_allocations" "minecraft" {
  node_uuid = data.calagopus_node.srv02.id
  ip        = "0.0.0.0"
  ports     = [25565, 25575]
}

variable "rcon_password" {
  type      = string
  sensitive = true
}

resource "calagopus_server" "survival" {
  name       = "Survival"
  node_uuid  = data.calagopus_node.srv02.id
  owner_uuid = data.calagopus_user.owner.id
  egg_uuid   = data.calagopus_egg.paper.id
  image      = data.calagopus_egg.paper.docker_images["Java 21"]
  startup    = data.calagopus_egg.paper.startup_commands["Default"]

  limits = {
    cpu    = 400
    memory = 8192
    disk   = 32768
  }

  allocation_uuid             = calagopus_node_allocations.minecraft.allocations["25565"]
  additional_allocation_uuids = [calagopus_node_allocations.minecraft.allocations["25575"]]

  variables = {
    MINECRAFT_VERSION = "latest"
  }
  secret_variables_wo      = { RCON_PASSWORD = var.rcon_password }
  secret_variables_version = 1

  # Destroying the server deletes its files. Set this to false and apply first.
  deletion_protection = true
}
