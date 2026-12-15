data "calagopus_nest" "minecraft" {
  name = "Minecraft"
}

data "calagopus_egg" "paper" {
  nest_uuid = data.calagopus_nest.minecraft.id
  name      = "Paper"
}

output "paper_images" {
  value = data.calagopus_egg.paper.docker_images
}
