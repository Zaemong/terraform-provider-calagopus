data "calagopus_node" "srv02" {
  name = "srv02"
}

# Reads the node token without storing it in the plan or state.
ephemeral "calagopus_node_token" "srv02" {
  node_uuid = data.calagopus_node.srv02.id
}

# Keep it in Vault for the tooling that configures Wings, through a
# write-only attribute.
resource "vault_kv_secret_v2" "srv02_wings_token" {
  mount = "secret"
  name  = "calagopus/srv02/wings-token"
  data_json_wo = jsonencode({
    token_id = ephemeral.calagopus_node_token.srv02.token_id
    token    = ephemeral.calagopus_node_token.srv02.token
  })
  data_json_wo_version = 1
}
