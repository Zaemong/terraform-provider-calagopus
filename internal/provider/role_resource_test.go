package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const roleAddr = "calagopus_role.test"

func roleLifecycleSteps(name string) []resource.TestStep {
	renamed := name + "-renamed"
	return []resource.TestStep{
		{
			Config: fmt.Sprintf(`
resource "calagopus_role" "test" {
  name               = %q
  description        = "created by terraform"
  require_two_factor = true
  admin_permissions  = ["nests.read", "locations.read"]
  server_permissions = ["control.console"]
}
`, name),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(roleAddr, "id", uuidRegexp),
				resource.TestCheckResourceAttr(roleAddr, "require_two_factor", "true"),
				resource.TestCheckResourceAttr(roleAddr, "admin_permissions.#", "2"),
				resource.TestCheckTypeSetElemAttr(roleAddr, "admin_permissions.*", "locations.read"),
				resource.TestCheckTypeSetElemAttr(roleAddr, "server_permissions.*", "control.console"),
			),
		},
		{
			// Rename, clear description, and fall back to the defaults: no 2FA and no permissions.
			Config: fmt.Sprintf(`
resource "calagopus_role" "test" {
  name = %q
}
`, renamed),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(roleAddr, plancheck.ResourceActionUpdate),
				},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(roleAddr, "name", renamed),
				resource.TestCheckNoResourceAttr(roleAddr, "description"),
				resource.TestCheckResourceAttr(roleAddr, "require_two_factor", "false"),
				resource.TestCheckResourceAttr(roleAddr, "admin_permissions.#", "0"),
				resource.TestCheckResourceAttr(roleAddr, "server_permissions.#", "0"),
			),
		},
		{ResourceName: roleAddr, ImportState: true, ImportStateVerify: true},
		{ResourceName: roleAddr, ImportState: true, ImportStateId: renamed, ImportStateVerify: true},
		{
			Config: fmt.Sprintf(`
resource "calagopus_role" "test" {
  name = %q
}

data "calagopus_role" "test" {
  name = calagopus_role.test.name
}
`, renamed),
			Check: resource.TestCheckResourceAttrPair("data.calagopus_role.test", "id", roleAddr, "id"),
		},
	}
}

func TestRole_fake(t *testing.T) {
	useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    roleLifecycleSteps("tf-test"),
	})
}

func TestAccRole(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    roleLifecycleSteps(acctest.RandomWithPrefix("tf-acc")),
	})
}

// The panel stores permissions in the order they were sent. A set ignores the order,
// so a role changed in the panel to the same permissions in another order has no diff.
func TestRole_fakePermissionOrder(t *testing.T) {
	f := useFakePanel(t)
	const config = `
resource "calagopus_role" "test" {
  name              = "order"
  admin_permissions = ["locations.read", "nests.read"]
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					f.lock(func() {
						for _, r := range f.roles {
							r.AdminPermissions = []string{"nests.read", "locations.read"}
						}
					})
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
	if got := f.roleByName("order"); got != nil {
		t.Errorf("role was not destroyed: %+v", got)
	}
}

func TestRole_fakeCreateConflict(t *testing.T) {
	f := useFakePanel(t)
	f.lock(func() { f.roles["x"] = roleFixture("x", "made-in-ui") })
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      `resource "calagopus_role" "test" { name = "made-in-ui" }`,
			ExpectError: regexp.MustCompile(`terraform import`),
		}},
	})
}
