# Backups on the Wings host.
resource "calagopus_backup_configuration" "local" {
  name        = "local"
  backup_disk = "local"
}

variable "s3_secret_key" {
  type      = string
  sensitive = true
}

resource "calagopus_backup_configuration" "s3" {
  name        = "s3"
  backup_disk = "s3"
  s3 = {
    access_key    = "AKIA..."
    secret_key_wo = var.s3_secret_key
    bucket        = "game-backups"
    region        = "auto"
    endpoint      = "https://s3.example.com"
  }
  # Change this after rotating the secret key, to send it again.
  secret_version = 1
}
