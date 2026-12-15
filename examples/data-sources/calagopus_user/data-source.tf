data "calagopus_user" "alice" {
  username = "alice"
}

output "alice_uuid" {
  value = data.calagopus_user.alice.id
}
