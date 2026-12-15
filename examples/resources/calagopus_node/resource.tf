resource "calagopus_location" "tokyo" {
  name = "Tokyo"
}

resource "calagopus_node" "srv02" {
  name          = "srv02"
  location_uuid = calagopus_location.tokyo.id
  url           = "https://wings.example.com:8443"
  sftp_host     = "sftp.example.com"
  memory        = 16384 # MiB
  disk          = 204800

  # Defaults: sftp_port = 2022, deployment_enabled = true, maintenance_enabled = false
}

# Browsers reach this Wings through the panel (APP_ENABLE_WINGS_PROXY=true),
# so Wings needs no public address of its own.
resource "calagopus_node" "srv03" {
  name          = "srv03"
  location_uuid = calagopus_location.tokyo.id
  url           = "http://10.0.0.13:8080"
  wings_proxy   = true
  memory        = 8192
  disk          = 102400
}
