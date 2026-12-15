# A public HTTPS repository.
resource "calagopus_egg_repository" "pelican" {
  name              = "pelican-eggs"
  git_repository    = "https://github.com/pelican-eggs/minecraft.git"
  default_nest_uuid = calagopus_nest.minecraft.id
  auto_sync         = true
}

# A private SSH repository. Secrets are write-only: Terraform sends them and does not
# keep them in state. Change secret_version to send them again after a rotation.
variable "eggs_deploy_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "calagopus_egg_repository" "private" {
  name           = "private-eggs"
  git_repository = "git@github.com:example/eggs.git"
  ssh_host_key   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"

  credentials = {
    type           = "private_key"
    username       = "git"
    private_key_wo = var.eggs_deploy_key
    secret_version = 1
  }
}
