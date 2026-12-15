package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const dbHostAddr = "calagopus_database_host.test"

func databaseHostConfig(name, body, links string) string {
	return testNode(name, "http://127.0.0.1:1") + fmt.Sprintf(`
resource "calagopus_database_host" "test" {
  name = %[1]q
  type = "mysql"
%[2]s
}
%[3]s
`, name, body, links)
}

const locationDBHostLink = `
resource "calagopus_location_database_host" "test" {
  location_uuid      = calagopus_location.test.id
  database_host_uuid = calagopus_database_host.test.id
}
`

const dbHostLinks = locationDBHostLink + `
resource "calagopus_node_database_host" "test" {
  node_uuid          = calagopus_node.test.id
  database_host_uuid = calagopus_database_host.test.id
}
`

func TestAccDatabaseHost(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	var id string
	details := `
  host        = "db.example.com"
  port        = 3306
  username    = "panel"
  password_wo = "pw-one"
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      databaseHostConfig(name, `  host = "db.example.com"`, ""),
				ExpectError: wrappedText("These attributes must be configured together"),
			},
			{
				Config: databaseHostConfig(name, details, dbHostLinks),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(dbHostAddr, &id),
					resource.TestCheckResourceAttr(dbHostAddr, "deployment_enabled", "true"),
					resource.TestCheckResourceAttr(dbHostAddr, "maintenance_enabled", "false"),
					resource.TestCheckResourceAttr(dbHostAddr, "host", "db.example.com"),
					resource.TestCheckResourceAttr(dbHostAddr, "port", "3306"),
					resource.TestCheckNoResourceAttr(dbHostAddr, "password_wo"),
					resource.TestCheckResourceAttrPair("calagopus_location_database_host.test", "database_host_uuid", dbHostAddr, "id"),
					resource.TestCheckResourceAttrPair("calagopus_node_database_host.test", "node_uuid", "calagopus_node.test", "id"),
				),
			},
			{
				ResourceName:            dbHostAddr,
				ImportState:             true,
				ImportStateId:           name,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"credentials_version"},
			},
			{
				ResourceName:      "calagopus_node_database_host.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "calagopus_location_database_host.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Settings without credentials, and the node link removed.
				Config: databaseHostConfig(name, details+`
  public_host         = "mysql.example.com"
  public_port         = 13306
  maintenance_enabled = true
`, locationDBHostLink),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(dbHostAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("calagopus_node_database_host.test", plancheck.ResourceActionDestroy),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(dbHostAddr, &id),
					resource.TestCheckResourceAttr(dbHostAddr, "public_port", "13306"),
					resource.TestCheckResourceAttr(dbHostAddr, "maintenance_enabled", "true"),
					func(s *terraform.State) error {
						if _, ok := s.RootModule().Resources["calagopus_node_database_host.test"]; ok {
							return fmt.Errorf("node link still in state")
						}
						return nil
					},
				),
			},
			{
				// Switch to a connection string. The panel hides it, so host and port go away.
				Config: databaseHostConfig(name, `
  connection_string_wo = "mysql://panel:pw-two@db2.example.com:3306"
  credentials_version  = 2
`, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(dbHostAddr, &id),
					resource.TestCheckNoResourceAttr(dbHostAddr, "host"),
					resource.TestCheckNoResourceAttr(dbHostAddr, "port"),
					resource.TestCheckNoResourceAttr(dbHostAddr, "public_host"),
				),
			},
		},
	})
}
