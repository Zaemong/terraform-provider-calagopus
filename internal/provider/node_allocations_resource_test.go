package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const allocAddr = "calagopus_node_allocations.test"

// testNode declares a location and a node for resources that need one.
func testNode(name, url string) string {
	return fmt.Sprintf(`
resource "calagopus_location" "test" { name = %[1]q }

resource "calagopus_node" "test" {
  name          = %[1]q
  location_uuid = calagopus_location.test.id
  url           = %[2]q
  memory        = 8192
  disk          = 10240
}
`, name, url)
}

func allocConfig(name, ip, alias, ports string) string {
	aliasLine := ""
	if alias != "" {
		aliasLine = fmt.Sprintf("ip_alias  = %q", alias)
	}
	return testNode(name, "http://127.0.0.1:1") + fmt.Sprintf(`
resource "calagopus_node_allocations" "test" {
  node_uuid = calagopus_node.test.id
  ip        = %q
  %s
  ports     = %s
}
`, ip, aliasLine, ports)
}

// sameAllocation checks that the allocation of port kept its UUID, so it was
// changed in place and not made again.
func sameAllocation(port string, saved *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got := s.RootModule().Resources[allocAddr].Primary.Attributes["allocations."+port]
		if *saved == "" {
			*saved = got
			return nil
		}
		if got != *saved {
			return fmt.Errorf("allocation of port %s changed from %s to %s", port, *saved, got)
		}
		return nil
	}
}

func TestAccNodeAllocations(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	var uuid25565 string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: allocConfig(name, "0.0.0.0", "play.example.com", "[25565, 25566]"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(allocAddr, "node_uuid", "calagopus_node.test", "id"),
					resource.TestCheckResourceAttr(allocAddr, "ip", "0.0.0.0"),
					resource.TestCheckResourceAttr(allocAddr, "ip_alias", "play.example.com"),
					resource.TestCheckResourceAttr(allocAddr, "ports.#", "2"),
					resource.TestCheckResourceAttr(allocAddr, "allocations.%", "2"),
					resource.TestMatchResourceAttr(allocAddr, "allocations.25565", uuidRegexp),
					resource.TestMatchResourceAttr(allocAddr, "allocations.25566", uuidRegexp),
					sameAllocation("25565", &uuid25565),
				),
			},
			{
				// Add a range, drop a port and clear the alias, in place.
				Config: allocConfig(name, "0.0.0.0", "", "setunion([25565], range(30000, 30003))"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(allocAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(allocAddr, "ip_alias"),
					resource.TestCheckResourceAttr(allocAddr, "ports.#", "4"),
					resource.TestCheckResourceAttr(allocAddr, "allocations.%", "4"),
					resource.TestCheckNoResourceAttr(allocAddr, "allocations.25566"),
					resource.TestMatchResourceAttr(allocAddr, "allocations.30002", uuidRegexp),
					sameAllocation("25565", &uuid25565),
				),
			},
			{
				// Move to another IP. The allocations keep their UUIDs.
				Config: allocConfig(name, "10.0.0.5", "mc.example.com", "setunion([25565], range(30000, 30003))"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(allocAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(allocAddr, "ip", "10.0.0.5"),
					resource.TestCheckResourceAttr(allocAddr, "ip_alias", "mc.example.com"),
					sameAllocation("25565", &uuid25565),
				),
			},
			{
				ResourceName:      allocAddr,
				ImportState:       true,
				ImportStateId:     name + "/10.0.0.5",
				ImportStateVerify: true,
			},
			{
				// A second resource cannot take ports that exist. The data source lists them.
				Config: allocConfig(name, "10.0.0.5", "mc.example.com", "setunion([25565], range(30000, 30003))") + `
resource "calagopus_node_allocations" "other" {
  node_uuid = calagopus_node.test.id
  ip        = "10.0.0.5"
  ports     = [30002, 40000]
}
`,
				ExpectError: wrappedText("Ports already allocated"),
			},
			{
				Config: allocConfig(name, "10.0.0.5", "mc.example.com", "setunion([25565], range(30000, 30003))") + `
data "calagopus_node_allocations" "test" {
  node_uuid  = calagopus_node.test.id
  ip         = "10.0.0.5"
  depends_on = [calagopus_node_allocations.test]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.calagopus_node_allocations.test", "allocations.#", "4"),
					resource.TestCheckResourceAttr("data.calagopus_node_allocations.test", "allocations.0.port", "25565"),
					resource.TestCheckResourceAttr("data.calagopus_node_allocations.test", "allocations.0.ip_alias", "mc.example.com"),
					resource.TestCheckNoResourceAttr("data.calagopus_node_allocations.test", "allocations.0.server_uuid"),
					resource.TestCheckResourceAttrPair("data.calagopus_node_allocations.test", "allocations.0.id", allocAddr, "allocations.25565"),
				),
			},
		},
	})
}

func TestIPValidator(t *testing.T) {
	for in, ok := range map[string]bool{
		"0.0.0.0":     true,
		"10.0.0.5":    true,
		"::":          true,
		"2001:db8::1": true,
		"2001:DB8::1": false,
		"010.0.0.5":   false,
		"10.0.0":      false,
		"fe80::1%en0": false,
		"example.com": false,
	} {
		var resp validator.StringResponse
		ipValidator{}.ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("ip"), ConfigValue: types.StringValue(in),
		}, &resp)
		if got := !resp.Diagnostics.HasError(); got != ok {
			t.Errorf("%q: valid = %v, want %v", in, got, ok)
		}
	}
}
