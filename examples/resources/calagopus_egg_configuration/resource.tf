# Applies to every server: users may add allocations from ports 30000-39999.
resource "calagopus_egg_configuration" "defaults" {
  name         = "defaults"
  matcher_json = jsonencode({ type = "all" })
  config_allocations = {
    user_self_assign = {
      enabled    = true
      start_port = 30000
      end_port   = 39999
    }
  }
}

# Minecraft servers outside the Tokyo location: a primary port in 25565-25665,
# a query port one above it, a custom startup command, and no firewall.
# order = 10 makes it apply after (and win over) "defaults".
resource "calagopus_egg_configuration" "minecraft" {
  name        = "minecraft"
  description = "Minecraft outside Tokyo"
  order       = 10
  matcher_json = jsonencode({
    type = "and"
    matchers = [
      { type = "nests", nests = [calagopus_nest.minecraft.id] },
      { type = "not", matcher = { type = "locations", locations = [calagopus_location.tokyo.id] } },
    ]
  })
  config_allocations = {
    deployment = {
      primary = {
        start_port         = 25565
        end_port           = 25665
        assign_to_variable = "SERVER_PORT"
      }
      additional = [
        { type = "add_primary", value = 1, assign_to_variable = "QUERY_PORT" },
      ]
    }
  }
  config_startup  = { allow_custom_startup_command = true }
  config_features = { firewall = false }
  config_routes = {
    order = [
      { type = "route", path = "/" },
      { type = "route", path = "/files" },
      { type = "divider", name = "Help" },
      { type = "redirect", name = "Wiki", destination = "https://wiki.example.com" },
    ]
  }
}
