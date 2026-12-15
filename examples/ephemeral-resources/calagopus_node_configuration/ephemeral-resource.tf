resource "calagopus_node" "srv02" {
  name          = "srv02"
  location_uuid = calagopus_location.tokyo.id
  url           = "https://srv02.example.com:8443"
  memory        = 16384
  disk          = 102400
}

# Builds /etc/pterodactyl/config.yml for the new node. Neither the plan nor
# the state keeps it.
ephemeral "calagopus_node_configuration" "srv02" {
  node_uuid = calagopus_node.srv02.id
  remote    = "https://panel.example.com"
}

# Hand it to the Wings host through a write-only attribute, here an SSM
# parameter the host reads at boot. Raise value_wo_version to send it again,
# such as after resetting the node token in the panel.
resource "aws_ssm_parameter" "srv02_wings_config" {
  name             = "/calagopus/srv02/wings-config"
  type             = "SecureString"
  value_wo         = ephemeral.calagopus_node_configuration.srv02.config_yaml
  value_wo_version = 1
}
