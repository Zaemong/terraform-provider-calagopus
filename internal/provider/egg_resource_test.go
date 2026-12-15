package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

const eggAddr = "calagopus_egg.test"

// accClient returns a client for the acceptance test panel, for steps that change
// the panel directly, as if someone used the panel UI.
func accClient(t *testing.T) *client.Client {
	t.Helper()
	c, err := client.New(os.Getenv(envURL), os.Getenv(envAPIKey))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func eggConfig(name, nest, file string) string {
	return fmt.Sprintf(`
resource "calagopus_nest" "a" {
  name   = "%[1]s-a"
  author = "tf@example.com"
}

resource "calagopus_nest" "b" {
  name   = "%[1]s-b"
  author = "tf@example.com"
}

resource "calagopus_egg" "test" {
  nest_uuid = calagopus_nest.%[2]s.id
  egg_json  = file("testdata/eggs/%[3]s")
}
`, name, nest, file)
}

// sameID checks that the resource kept its id, so it was changed in place.
func sameID(addr string, saved *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got := s.RootModule().Resources[addr].Primary.ID
		if *saved == "" {
			*saved = got
			return nil
		}
		if got != *saved {
			return fmt.Errorf("%s was replaced: id %s became %s", addr, *saved, got)
		}
		return nil
	}
}

func TestAccEgg_json(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	var id string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: eggConfig(name, "a", "egg-test.json"),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(eggAddr, &id),
					resource.TestMatchResourceAttr(eggAddr, "id", uuidRegexp),
					resource.TestCheckResourceAttr(eggAddr, "name", "Terraform Test"),
					resource.TestCheckResourceAttr(eggAddr, "author", "tf@example.com"),
					resource.TestCheckResourceAttr(eggAddr, "description", "Prints a line and sleeps."),
					resource.TestCheckResourceAttr(eggAddr, "docker_images.Alpine", "ghcr.io/parkervcp/yolks:alpine"),
					resource.TestCheckResourceAttr(eggAddr, "startup_commands.%", "1"),
					resource.TestCheckResourceAttr(eggAddr, "variables.#", "1"),
					resource.TestCheckResourceAttr(eggAddr, "variables.0.env_variable", "MESSAGE"),
					resource.TestCheckResourceAttr(eggAddr, "variables.0.default_value", "hello"),
					resource.TestCheckResourceAttr(eggAddr, "variables.0.user_editable", "true"),
					resource.TestCheckNoResourceAttr(eggAddr, "repository_uuid"),
					resource.TestCheckNoResourceAttr(eggAddr, "repository_hash"),
				),
			},
			{
				// A new version of the file updates the egg in place.
				Config: eggConfig(name, "a", "egg-test-v2.json"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(eggAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(eggAddr, &id),
					resource.TestCheckResourceAttr(eggAddr, "description", "Prints a line and sleeps longer."),
					resource.TestCheckResourceAttr(eggAddr, "docker_images.%", "2"),
					resource.TestCheckResourceAttr(eggAddr, "variables.#", "2"),
				),
			},
			{
				// A change made in the panel shows up in the plan, and apply puts the file back.
				PreConfig: func() {
					c := accClient(t)
					nest := findNest(t, c, name+"-a")
					if err := c.UpdateEggFromJSON(context.Background(), nest, id,
						mustRead(t, "testdata/eggs/egg-test.json")); err != nil {
						t.Fatal(err)
					}
				},
				Config: eggConfig(name, "a", "egg-test-v2.json") + `
data "calagopus_egg" "test" {
  nest_uuid  = calagopus_nest.a.id
  name       = "Terraform Test"
  depends_on = [calagopus_egg.test]
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(eggAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(eggAddr, "description", "Prints a line and sleeps longer."),
					resource.TestCheckResourceAttrPair("data.calagopus_egg.test", "id", eggAddr, "id"),
					resource.TestCheckResourceAttr("data.calagopus_egg.test", "variables.#", "2"),
					resource.TestCheckResourceAttr("data.calagopus_egg.test", "docker_images.Debian", "ghcr.io/parkervcp/yolks:debian"),
				),
			},
			{
				ResourceName:            eggAddr,
				ImportState:             true,
				ImportStateId:           name + "-a/Terraform Test",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"egg_json"},
			},
			{
				// Move to the other nest.
				Config: eggConfig(name, "b", "egg-test-v2.json"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(eggAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(eggAddr, &id),
					resource.TestCheckResourceAttrPair(eggAddr, "nest_uuid", "calagopus_nest.b", "id"),
				),
			},
			{
				// The same name in the same nest is refused.
				Config: eggConfig(name, "b", "egg-test-v2.json") + `
resource "calagopus_egg" "dup" {
  nest_uuid  = calagopus_nest.b.id
  egg_json   = file("testdata/eggs/egg-test-v2.json")
  depends_on = [calagopus_egg.test]
}
`,
				ExpectError: wrappedText("Egg already exists"),
			},
		},
	})
}

func findNest(t *testing.T, c *client.Client, name string) string {
	t.Helper()
	n, err := c.FindNestByName(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return n.UUID
}

func mustRead(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// testEggRepository is a public repository of Pterodactyl eggs. The test panel
// clones it, so the repository test needs network access.
const testEggRepository = "https://github.com/pelican-eggs/minecraft.git"

var regexpHex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestAccEgg_repository(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	config := func(path, follow string) string {
		return fmt.Sprintf(`
resource "calagopus_nest" "test" {
  name   = %[1]q
  author = "tf@example.com"
}

resource "calagopus_egg_repository" "test" {
  name           = %[1]q
  git_repository = %[2]q
}

resource "calagopus_egg" "test" {
  nest_uuid         = calagopus_nest.test.id
  repository_uuid   = calagopus_egg_repository.test.id
  repository_path   = %[3]q
  %[4]s
}
`, name, testEggRepository, path, follow)
	}
	var id string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				// The repository was never synced: the provider syncs it to find the egg.
				Config: config("java/paper/pterodactyl-egg-paper.json", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(eggAddr, &id),
					resource.TestCheckResourceAttr(eggAddr, "name", "Paper"),
					resource.TestMatchResourceAttr(eggAddr, "repository_hash", regexpHex64),
					resource.TestCheckResourceAttr(eggAddr, "follow_repository", "true"),
					resource.TestCheckNoResourceAttr(eggAddr, "egg_json"),
				),
			},
			{
				// A change made in the panel makes the egg differ from the repository
				// version. Apply installs the repository version again.
				PreConfig: func() {
					c := accClient(t)
					nest := findNest(t, c, name)
					if err := c.UpdateEggFromJSON(context.Background(), nest, id,
						mustRead(t, "testdata/eggs/egg-test.json")); err != nil {
						t.Fatal(err)
					}
				},
				Config: config("java/paper/pterodactyl-egg-paper.json", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(eggAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(eggAddr, &id),
					resource.TestCheckResourceAttr(eggAddr, "name", "Paper"),
					resource.TestMatchResourceAttr(eggAddr, "repository_hash", regexpHex64),
				),
			},
			{
				ResourceName:            eggAddr,
				ImportState:             true,
				ImportStateIdFunc:       func(*terraform.State) (string, error) { return name + "/Paper", nil },
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"repository_path"},
			},
			{
				// Switch to another egg of the repository, then to an egg file.
				Config: config("./java/purpur/egg-purpur.yaml", "follow_repository = false"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(eggAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(eggAddr, &id),
					resource.TestCheckResourceAttr(eggAddr, "name", "Purpur"),
					resource.TestCheckResourceAttr(eggAddr, "follow_repository", "false"),
				),
			},
		},
	})
}
