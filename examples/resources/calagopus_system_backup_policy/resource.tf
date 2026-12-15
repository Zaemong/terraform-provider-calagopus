# Back up every server of a location at 03:00, plus one server of another
# location. Keep the last 7 daily and 4 weekly backups.
resource "calagopus_system_backup_policy" "nightly" {
  name                      = "nightly"
  description               = "Nightly backups of the Tokyo servers"
  backup_configuration_uuid = calagopus_backup_configuration.local.id
  cron                      = "0 0 3 * * *"
  parallelism               = 4

  retention = {
    daily  = 7
    weekly = 4
  }

  location_uuids = [calagopus_location.tokyo.id]
  server_uuids   = [calagopus_server.survival.id]
}

# A database policy backs up the databases of database agent hosts.
resource "calagopus_system_backup_policy" "databases" {
  name                      = "databases"
  kind                      = "database_instance"
  cron                      = "0 30 4 * * Sun"
  backup_configuration_uuid = calagopus_backup_configuration.local.id
  retention                 = { count = 10 }
  database_agent_host_uuids = ["6f1c2b9e-3d4a-4c1e-9a7b-2e8f0d5c4b3a"]
}
