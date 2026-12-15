package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

const policyAddr = "calagopus_system_backup_policy.test"

func TestNormalizeCron(t *testing.T) {
	for in, want := range map[string]string{
		"0 0 3 * * MON":           "0 0 3 * * 1",
		" 0  0 3 * jan-mar sun ":  "0 0 3 * 1-3 0",
		"0 0 3 1 Dec Mon-Fri":     "0 0 3 1 12 1-5",
		"0 0 3 * * 5#2":           "0 0 3 * * 5#2",
		"0 0 3 15W * *":           "0 0 3 15W * *",
		"0 0 3 * * sun,Wed,thu":   "0 0 3 * * 0,3,4",
		"*/5 * * * *":             "*/5 * * * *",
		"0 0 0 1 JAN * 2027-2030": "0 0 0 1 1 * 2027-2030",
	} {
		if got := normalizeCron(in); got != want {
			t.Errorf("normalizeCron(%q) = %q, want %q", in, got, want)
		}
	}
}

// policyConfig is a backup configuration, a location, a node with a server and
// a second location, plus the policy with the given body.
func policyConfig(name, wingsURL, policy string) string {
	return serverConfig(name, wingsURL, "[25565]", `
  name                = "Policy Target"
  startup             = "echo started"
  limits              = { cpu = 100, memory = 1024, disk = 2048 }
  allocation_uuid     = local.alloc["25565"]
  deletion_protection = false
`) + fmt.Sprintf(`
resource "calagopus_backup_configuration" "test" {
  name        = %[1]q
  backup_disk = "local"
}

resource "calagopus_location" "b" { name = "%[1]s-b" }

resource "calagopus_system_backup_policy" "test" {
  name = %[1]q
%[2]s
}
`, name, policy)
}

// panelTargets checks the targets the panel has for the policy.
func panelTargets(t *testing.T, id *string, target client.SystemBackupPolicyTarget, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := accClient(t).SystemBackupPolicyTargets(context.Background(), *id, target)
		if err != nil {
			return err
		}
		var resolved []string
		for _, w := range want {
			// w is a resource address; take its id.
			resolved = append(resolved, s.RootModule().Resources[w].Primary.ID)
		}
		sort.Strings(got)
		sort.Strings(resolved)
		if strings.Join(got, ",") != strings.Join(resolved, ",") {
			return fmt.Errorf("panel targets %v, want %v", got, resolved)
		}
		return nil
	}
}

func TestAccSystemBackupPolicy(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	_, wingsURL := startFakeWings(t)
	var id, locA, locB string
	changed := `
  description               = "nightly"
  backup_configuration_uuid = calagopus_backup_configuration.test.id
  enabled                   = false
  cron                      = "0 30 3 * * 1-5"
  retention                 = { count = 3, daily = 7 }
  parallelism               = 4
  location_uuids            = [calagopus_location.b.id]
  node_uuids                = [calagopus_node.test.id]
  server_uuids              = [calagopus_server.test.id]
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      policyConfig(name, wingsURL, `  cron = "0 0 *"`),
				ExpectError: wrappedText("write 5 to 7"),
			},
			{
				Config: policyConfig(name, wingsURL, `
  kind       = "database_instance"
  node_uuids = [calagopus_node.test.id]
`),
				ExpectError: wrappedText("Nodes need a server policy"),
			},
			{
				Config:      policyConfig(name, wingsURL, `  database_agent_host_uuids = ["00000000-0000-4000-8000-000000000000"]`),
				ExpectError: wrappedText("Database agent hosts need a database policy"),
			},
			{
				// The panel form's defaults.
				Config: policyConfig(name, wingsURL, `  location_uuids = [calagopus_location.test.id]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(policyAddr, &id),
					resource.TestMatchResourceAttr(policyAddr, "id", uuidRegexp),
					resource.TestCheckNoResourceAttr(policyAddr, "description"),
					resource.TestCheckNoResourceAttr(policyAddr, "backup_configuration_uuid"),
					resource.TestCheckResourceAttr(policyAddr, "enabled", "true"),
					resource.TestCheckResourceAttr(policyAddr, "kind", "server"),
					resource.TestCheckResourceAttr(policyAddr, "cron", "0 0 0 * * *"),
					resource.TestCheckResourceAttr(policyAddr, "parallelism", "2"),
					resource.TestCheckResourceAttr(policyAddr, "retention.count", "0"),
					resource.TestCheckResourceAttr(policyAddr, "retention.yearly", "0"),
					resource.TestCheckResourceAttr(policyAddr, "location_uuids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(policyAddr, "location_uuids.*", "calagopus_location.test", "id"),
					resource.TestCheckResourceAttr(policyAddr, "node_uuids.#", "0"),
					resource.TestCheckResourceAttr(policyAddr, "server_uuids.#", "0"),
					resource.TestCheckResourceAttr(policyAddr, "database_agent_host_uuids.#", "0"),
					resource.TestCheckResourceAttr(policyAddr, "delete_backups", "false"),
					panelTargets(t, &id, client.PolicyLocations, "calagopus_location.test"),
				),
			},
			{
				// Every field, and each target list changes.
				Config: policyConfig(name, wingsURL, changed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(policyAddr, &id),
					resource.TestCheckResourceAttr(policyAddr, "description", "nightly"),
					resource.TestCheckResourceAttrPair(policyAddr, "backup_configuration_uuid", "calagopus_backup_configuration.test", "id"),
					resource.TestCheckResourceAttr(policyAddr, "enabled", "false"),
					resource.TestCheckResourceAttr(policyAddr, "cron", "0 30 3 * * 1-5"),
					resource.TestCheckResourceAttr(policyAddr, "retention.count", "3"),
					resource.TestCheckResourceAttr(policyAddr, "retention.daily", "7"),
					resource.TestCheckResourceAttr(policyAddr, "retention.weekly", "0"),
					resource.TestCheckResourceAttr(policyAddr, "parallelism", "4"),
					resource.TestCheckTypeSetElemAttrPair(policyAddr, "location_uuids.*", "calagopus_location.b", "id"),
					resource.TestCheckTypeSetElemAttrPair(policyAddr, "node_uuids.*", "calagopus_node.test", "id"),
					resource.TestCheckTypeSetElemAttrPair(policyAddr, "server_uuids.*", serverAddr, "id"),
					sameID("calagopus_location.test", &locA),
					sameID("calagopus_location.b", &locB),
					panelTargets(t, &id, client.PolicyLocations, "calagopus_location.b"),
					panelTargets(t, &id, client.PolicyNodes, "calagopus_node.test"),
					panelTargets(t, &id, client.PolicyServers, serverAddr),
				),
			},
			{
				ResourceName:      policyAddr,
				ImportState:       true,
				ImportStateId:     name,
				ImportStateVerify: true,
			},
			{
				// Weekday names: the panel stores numbers, and the configured spelling stays.
				Config: policyConfig(name, wingsURL, strings.Replace(changed, "1-5", "Mon-Fri", 1)),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(policyAddr, &id),
					resource.TestCheckResourceAttr(policyAddr, "cron", "0 30 3 * * Mon-Fri"),
					func(*terraform.State) error {
						p, err := accClient(t).GetSystemBackupPolicy(context.Background(), id)
						if err != nil {
							return err
						}
						if p.Cron != "0 30 3 * * 1-5" {
							return fmt.Errorf("panel cron %q", p.Cron)
						}
						return nil
					},
				),
			},
			{
				// Targets changed in the panel are put back.
				PreConfig: func() {
					c, ctx := accClient(t), context.Background()
					if err := c.RemoveSystemBackupPolicyTarget(ctx, id, client.PolicyLocations, locB); err != nil {
						t.Fatal(err)
					}
					if err := c.AddSystemBackupPolicyTarget(ctx, id, client.PolicyLocations, locA); err != nil {
						t.Fatal(err)
					}
				},
				Config: policyConfig(name, wingsURL, strings.Replace(changed, "1-5", "Mon-Fri", 1)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(policyAddr, &id),
					resource.TestCheckResourceAttr(policyAddr, "location_uuids.#", "1"),
					panelTargets(t, &id, client.PolicyLocations, "calagopus_location.b"),
				),
			},
			{
				// Unset fields go back to the defaults.
				Config: policyConfig(name, wingsURL, `  location_uuids = [calagopus_location.test.id, calagopus_location.b.id]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(policyAddr, &id),
					resource.TestCheckNoResourceAttr(policyAddr, "description"),
					resource.TestCheckNoResourceAttr(policyAddr, "backup_configuration_uuid"),
					resource.TestCheckResourceAttr(policyAddr, "enabled", "true"),
					resource.TestCheckResourceAttr(policyAddr, "cron", "0 0 0 * * *"),
					resource.TestCheckResourceAttr(policyAddr, "retention.count", "0"),
					resource.TestCheckResourceAttr(policyAddr, "location_uuids.#", "2"),
					resource.TestCheckResourceAttr(policyAddr, "node_uuids.#", "0"),
					resource.TestCheckResourceAttr(policyAddr, "server_uuids.#", "0"),
					panelTargets(t, &id, client.PolicyLocations, "calagopus_location.test", "calagopus_location.b"),
					panelTargets(t, &id, client.PolicyNodes),
					panelTargets(t, &id, client.PolicyServers),
				),
			},
			{
				// The panel cannot change kind.
				Config: policyConfig(name, wingsURL, `  kind = "database_instance"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(policyAddr, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(policyAddr, "kind", "database_instance"),
					resource.TestCheckResourceAttr(policyAddr, "location_uuids.#", "0"),
				),
			},
		},
	})
}

// TestAccSystemBackupPolicyRefusals covers what only the panel refuses.
func TestAccSystemBackupPolicyRefusals(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	config := func(policies string) string {
		return fmt.Sprintf(`
resource "calagopus_backup_configuration" "btrfs" {
  name        = "%[1]s-btrfs"
  backup_disk = "btrfs"
}

resource "calagopus_system_backup_policy" "a" {
  name = %[1]q
}
%[2]s
`, name, policies)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(fmt.Sprintf(`
resource "calagopus_system_backup_policy" "db" {
  name                      = "%s-db"
  kind                      = "database_instance"
  backup_configuration_uuid = calagopus_backup_configuration.btrfs.id
}
`, name)),
				ExpectError: wrappedText("database backups cannot be created on a btrfs or zfs backup configuration"),
			},
			{
				Config: config(fmt.Sprintf(`
resource "calagopus_system_backup_policy" "dup" {
  name       = %q
  depends_on = [calagopus_system_backup_policy.a]
}
`, name)),
				ExpectError: wrappedText("System backup policy already exists"),
			},
			{
				Config: config(""),
				Check:  resource.TestCheckResourceAttr("calagopus_system_backup_policy.a", "name", name),
			},
		},
	})
}
