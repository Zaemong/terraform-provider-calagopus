resource "calagopus_location_database_host" "home" {
  location_uuid      = calagopus_location.home.id
  database_host_uuid = calagopus_database_host.mariadb.id
}
