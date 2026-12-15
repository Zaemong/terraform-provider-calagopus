package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const eggConfAddr = "calagopus_egg_configuration.test"

func TestNormalizeMatcher(t *testing.T) {
	ok := map[string]string{
		`{"type":"all"}`: `{"type":"all"}`,
		`{"eggs":["0195F0A8-1111-7000-8000-000000000001"],"type":"eggs"}`:                                  `{"eggs":["0195f0a8-1111-7000-8000-000000000001"],"type":"eggs"}`,
		`{"type":"and","matchers":[{"type":"or","matchers":[{"type":"not","matcher":{"type":"never"}}]}]}`: `{"matchers":[{"matchers":[{"matcher":{"type":"never"},"type":"not"}],"type":"or"}],"type":"and"}`,
		`{"type":"nodes","nodes":[]}`: `{"nodes":[],"type":"nodes"}`,
	}
	for in, want := range ok {
		got, err := normalizeMatcher(in)
		if err != nil || got != want {
			t.Errorf("normalizeMatcher(%s) = %s, %v; want %s", in, got, err, want)
		}
	}
	bad := map[string]string{
		`[]`:                             "must be a JSON object",
		`{"eggs":[]}`:                    "needs a type",
		`{"type":"egg"}`:                 `unknown type "egg"`,
		`{"type":"eggs"}`:                "needs eggs",
		`{"type":"eggs","eggs":["x"]}`:   "is not a UUID",
		`{"type":"all","eggs":[]}`:       "does not take eggs",
		`{"type":"not","matcher":"all"}`: "must be a JSON object",
		`{"type":"or","matchers":{}}`:    "must be a list",
		`{"type":"nests","nests":null}`:  "must be a list of UUIDs",
		`{"type":"and","matchers":[{"type":"and","matchers":[{"type":"and","matchers":[{"type":"not","matcher":{"type":"all"}}]}]}]}`: "at most 3 deep",
	}
	for in, want := range bad {
		if _, err := normalizeMatcher(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("normalizeMatcher(%s) error = %v; want %q", in, err, want)
		}
	}
}

func eggConfDeps(name string) string {
	return fmt.Sprintf(`
resource "calagopus_nest" "test" {
  name   = %[1]q
  author = "tf@example.com"
}

resource "calagopus_egg" "test" {
  nest_uuid = calagopus_nest.test.id
  egg_json  = file("testdata/eggs/egg-test.json")
}

resource "calagopus_location" "test" { name = %[1]q }
`, name)
}

func eggConfResource(label, name, body string) string {
	return fmt.Sprintf(`
resource "calagopus_egg_configuration" %q {
  name = %q
%s
}
`, label, name, body)
}

const eggOnlyMatcher = `  matcher_json = jsonencode({ type = "eggs", eggs = [calagopus_egg.test.id] })`

func TestAccEggConfiguration(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	other := name + "-other"
	var id string
	invalid := func(body, msg string) resource.TestStep {
		return resource.TestStep{Config: eggConfResource("test", name, body), ExpectError: wrappedText(msg)}
	}
	full := `
  description  = "game servers"
  order        = 5
  matcher_json = jsonencode({
    type = "and"
    matchers = [
      { type = "or", matchers = [
        { type = "eggs", eggs = [calagopus_egg.test.id] },
        { type = "nests", nests = [calagopus_nest.test.id] },
      ] },
      { type = "not", matcher = { type = "locations", locations = [upper(calagopus_location.test.id)] } },
    ]
  })
  config_allocations = {
    user_self_assign = {
      enabled    = true
      start_port = 30000
      end_port   = 30100
    }
    deployment = {
      dedicated = true
      primary = {
        start_port         = 25565
        end_port           = 25600
        assign_to_variable = "SERVER_PORT"
      }
      additional = [
        { type = "random" },
        { type = "range", start_port = 40000, end_port = 40010 },
        { type = "add_primary", value = 1, assign_to_variable = "QUERY_PORT" },
        { type = "multiply_primary", value = 1.5 },
      ]
    }
  }
  config_startup = { allow_custom_startup_command = true }
  config_routes = {
    order = [
      { type = "route", path = "/" },
      { type = "divider", name = "Files" },
      { type = "route", path = "/files", icon = "fontawesome:solid:folder" },
      { type = "redirect", name = "Wiki", name_translations = { de = "Wiki (de)" }, destination = "https://wiki.example.com" },
    ]
  }
  config_features = { firewall = false }
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			invalid(`  matcher_json = jsonencode({ type = "egg" })`, `unknown type "egg"`),
			invalid(`  matcher_json = jsonencode({ type = "eggs", eggs = ["not-a-uuid"] })`, "is not a UUID"),
			invalid(`  matcher_json = jsonencode({ type = "all", eggs = [] })`, "does not take eggs"),
			invalid(`  matcher_json = jsonencode({ type = "not", matcher = { type = "not", matcher = { type = "not", matcher = { type = "not", matcher = { type = "all" } } } } })`,
				"at most 3 deep"),
			invalid(`
  matcher_json = jsonencode({ type = "all" })
  order        = -1
`, "must be between 0 and 32767"),
			invalid(`
  matcher_json       = jsonencode({ type = "all" })
  config_allocations = { user_self_assign = { start_port = 2000, end_port = 2000 } }
`, "end_port must be above start_port"),
			invalid(`
  matcher_json       = jsonencode({ type = "all" })
  config_allocations = { deployment = { primary = { start_port = 3000, end_port = 2000 } } }
`, "end_port must be at least start_port"),
			invalid(`
  matcher_json       = jsonencode({ type = "all" })
  config_allocations = { deployment = { additional = [{ type = "range", start_port = 2000 }] } }
`, "needs start_port and end_port"),
			invalid(`
  matcher_json       = jsonencode({ type = "all" })
  config_allocations = { deployment = { additional = [{ type = "add_primary", value = 1.5 }] } }
`, "needs a whole number from 0 to 65535"),
			invalid(`
  matcher_json  = jsonencode({ type = "all" })
  config_routes = { order = [{ type = "route", name = "Home" }] }
`, `type = "route" needs path`),
			invalid(`
  matcher_json  = jsonencode({ type = "all" })
  config_routes = { order = [{ type = "redirect", name = "x", destination = "https://x", icon = "Bad Icon" }] }
`, "must be an icon identifier"),
			{
				Config: eggConfDeps(name) + eggConfResource("test", name, eggOnlyMatcher),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(eggConfAddr, &id),
					resource.TestMatchResourceAttr(eggConfAddr, "id", uuidRegexp),
					resource.TestCheckResourceAttr(eggConfAddr, "order", "0"),
					resource.TestCheckNoResourceAttr(eggConfAddr, "description"),
					resource.TestCheckNoResourceAttr(eggConfAddr, "config_allocations.%"),
					resource.TestCheckNoResourceAttr(eggConfAddr, "config_startup.%"),
					resource.TestCheckNoResourceAttr(eggConfAddr, "config_routes.%"),
					resource.TestCheckNoResourceAttr(eggConfAddr, "config_features.%"),
					resource.TestCheckResourceAttrSet(eggConfAddr, "created"),
				),
			},
			{
				Config: eggConfDeps(name) + eggConfResource("test", name, full),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(eggConfAddr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(eggConfAddr, &id),
					resource.TestCheckResourceAttr(eggConfAddr, "description", "game servers"),
					resource.TestCheckResourceAttr(eggConfAddr, "order", "5"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.user_self_assign.enabled", "true"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.user_self_assign.require_primary_allocation", "true"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.deployment.primary.assign_to_variable", "SERVER_PORT"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.deployment.additional.#", "4"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.deployment.additional.1.end_port", "40010"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.deployment.additional.3.value", "1.5"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_startup.allow_custom_startup_command", "true"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_routes.order.#", "4"),
					resource.TestCheckNoResourceAttr(eggConfAddr, "config_routes.order.1.name_translations.%"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_routes.order.3.name_translations.de", "Wiki (de)"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_features.firewall", "false"),
					resource.TestCheckNoResourceAttr(eggConfAddr, "config_features.private_network"),
					func(*terraform.State) error {
						e, err := accClient(t).GetEggConfiguration(context.Background(), id)
						if err != nil {
							return err
						}
						if e.ConfigFeatures == nil || e.ConfigFeatures.Firewall == nil || *e.ConfigFeatures.Firewall ||
							e.ConfigFeatures.PrivateNetwork != nil {
							return fmt.Errorf("config_features in the panel: %+v", e.ConfigFeatures)
						}
						if e.ConfigAllocations == nil || e.ConfigAllocations.Deployment.Additional[2].Mode.Type != "add_primary" {
							return fmt.Errorf("config_allocations in the panel: %+v", e.ConfigAllocations)
						}
						if !strings.Contains(string(e.Matcher), `"locations"`) {
							return fmt.Errorf("matcher in the panel: %s", e.Matcher)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      eggConfAddr,
				ImportState:       true,
				ImportStateId:     name,
				ImportStateVerify: true,
				// The configuration writes a location UUID in upper case; the panel stores it in lower case.
				ImportStateVerifyIgnore: []string{"matcher_json"},
			},
			{
				// Removing sections clears them in the panel; an empty config_allocations gets the form's defaults.
				Config: eggConfDeps(name) + eggConfResource("test", name, eggOnlyMatcher+`
  config_allocations = {}
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(eggConfAddr, &id),
					resource.TestCheckNoResourceAttr(eggConfAddr, "description"),
					resource.TestCheckResourceAttr(eggConfAddr, "order", "0"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.user_self_assign.enabled", "false"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.user_self_assign.start_port", "1"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.user_self_assign.end_port", "65535"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.deployment.dedicated", "false"),
					resource.TestCheckNoResourceAttr(eggConfAddr, "config_allocations.deployment.primary.%"),
					resource.TestCheckResourceAttr(eggConfAddr, "config_allocations.deployment.additional.#", "0"),
					resource.TestCheckNoResourceAttr(eggConfAddr, "config_startup.%"),
					func(*terraform.State) error {
						e, err := accClient(t).GetEggConfiguration(context.Background(), id)
						if err != nil {
							return err
						}
						if e.Description != nil || e.ConfigStartup != nil || e.ConfigRoutes != nil || e.ConfigFeatures != nil {
							return fmt.Errorf("sections left in the panel: %+v", e)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      eggConfAddr,
				ImportState:       true,
				ImportStateIdFunc: func(*terraform.State) (string, error) { return id, nil },
				ImportStateVerify: true,
			},
			{
				Config: eggConfDeps(name) + eggConfResource("test", name, eggOnlyMatcher) +
					eggConfResource("other", other, `  matcher_json = jsonencode({ type = "never" })`),
			},
			{
				// Renaming onto a taken name is refused.
				Config: eggConfDeps(name) + eggConfResource("test", other, eggOnlyMatcher) +
					eggConfResource("other", other, `  matcher_json = jsonencode({ type = "never" })`),
				ExpectError: wrappedText("Egg configuration name already in use"),
			},
			{
				// Creating one with a taken name is refused, with an import hint.
				Config: eggConfDeps(name) + eggConfResource("test", name, eggOnlyMatcher) +
					eggConfResource("other", other, `  matcher_json = jsonencode({ type = "never" })`) +
					eggConfResource("dup", name, `  matcher_json = jsonencode({ type = "never" })`),
				ExpectError: wrappedText("terraform import"),
			},
			{
				Config: eggConfDeps(name) + eggConfResource("test", name, eggOnlyMatcher) +
					eggConfResource("other", other, `  matcher_json = jsonencode({ type = "never" })`),
				Check: sameID(eggConfAddr, &id),
			},
		},
	})
}
