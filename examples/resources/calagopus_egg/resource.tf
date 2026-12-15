resource "calagopus_nest" "minecraft" {
  name   = "Minecraft"
  author = "admin@example.com"
}

# From an egg file in this repository.
resource "calagopus_egg" "vanilla" {
  nest_uuid = calagopus_nest.minecraft.id
  egg_json  = file("${path.module}/eggs/egg-vanilla.json")
}

# From an egg repository. Apply follows new versions after the repository syncs.
resource "calagopus_egg_repository" "pelican" {
  name           = "pelican-eggs/minecraft"
  git_repository = "https://github.com/pelican-eggs/minecraft.git"
  auto_sync      = true
}

resource "calagopus_egg" "paper" {
  nest_uuid       = calagopus_nest.minecraft.id
  repository_uuid = calagopus_egg_repository.pelican.id
  repository_path = "java/paper/pterodactyl-egg-paper.json"
}
