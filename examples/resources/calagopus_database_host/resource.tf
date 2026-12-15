variable "mariadb_password" {
  type      = string
  sensitive = true
}

resource "calagopus_database_host" "mariadb" {
  name        = "mariadb"
  type        = "mysql"
  host        = "10.0.10.3"
  port        = 3306
  username    = "calagopus"
  password_wo = var.mariadb_password
  # Change this after rotating the password, to send it again.
  credentials_version = 1

  # What users see and connect to.
  public_host = "db.example.com"
  public_port = 3306
}
