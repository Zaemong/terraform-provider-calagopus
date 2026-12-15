package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const locationAddr = "calagopus_location.test"

// locationLifecycleSteps creates, changes, imports and looks up one location.
// The same steps run against the fake panel and, with TF_ACC=1, a real panel.
func locationLifecycleSteps(name string) []resource.TestStep {
	renamed := name + "-renamed"
	return []resource.TestStep{
		{
			Config: fmt.Sprintf(`
resource "calagopus_location" "test" {
  name        = %q
  description = "created by terraform"
  flag        = "jp"
}
`, name),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(locationAddr, "id", uuidRegexp),
				resource.TestCheckResourceAttr(locationAddr, "name", name),
				resource.TestCheckResourceAttr(locationAddr, "description", "created by terraform"),
				resource.TestCheckResourceAttr(locationAddr, "flag", "jp"),
				resource.TestCheckNoResourceAttr(locationAddr, "backup_configuration_uuid"),
				resource.TestCheckResourceAttrSet(locationAddr, "created"),
			),
		},
		{
			// Rename in place and clear description. The id must not change.
			Config: fmt.Sprintf(`
resource "calagopus_location" "test" {
  name = %q
  flag = "jp"
}
`, renamed),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(locationAddr, plancheck.ResourceActionUpdate),
				},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(locationAddr, "name", renamed),
				resource.TestCheckNoResourceAttr(locationAddr, "description"),
			),
		},
		{
			ResourceName:      locationAddr,
			ImportState:       true,
			ImportStateVerify: true,
		},
		{
			ResourceName:      locationAddr,
			ImportState:       true,
			ImportStateId:     renamed,
			ImportStateVerify: true,
		},
		{
			Config: fmt.Sprintf(`
resource "calagopus_location" "test" {
  name = %q
  flag = "jp"
}

data "calagopus_location" "test" {
  name = calagopus_location.test.name
}
`, renamed),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair("data.calagopus_location.test", "id", locationAddr, "id"),
				resource.TestCheckResourceAttr("data.calagopus_location.test", "flag", "jp"),
			),
		},
	}
}

func TestLocation_fake(t *testing.T) {
	useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    locationLifecycleSteps("tf-test"),
	})
}

func TestAccLocation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    locationLifecycleSteps(acctest.RandomWithPrefix("tf-acc")),
	})
}

func TestLocation_fakeCreateConflict(t *testing.T) {
	f := useFakePanel(t)
	f.addLocation("made-in-ui")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      `resource "calagopus_location" "test" { name = "made-in-ui" }`,
			ExpectError: regexp.MustCompile(`terraform import`),
		}},
	})
}

func TestLocation_fakeDeletedOutsideTerraform(t *testing.T) {
	f := useFakePanel(t)
	const config = `resource "calagopus_location" "test" { name = "gone" }`
	var firstID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					firstID = s.RootModule().Resources[locationAddr].Primary.ID
					return nil
				},
			},
			{
				// Someone deletes the location in the panel. Terraform creates it again.
				PreConfig: func() { f.deleteLocationByName("gone") },
				Config:    config,
				Check: func(s *terraform.State) error {
					got := s.RootModule().Resources[locationAddr].Primary.ID
					if got == firstID {
						return fmt.Errorf("id %s was not replaced", got)
					}
					if f.locationByName("gone") == nil {
						return fmt.Errorf("location was not created again")
					}
					return nil
				},
			},
		},
	})
}

func TestLocation_fakeImportUnknownName(t *testing.T) {
	useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:        `resource "calagopus_location" "test" { name = "nowhere" }`,
			ResourceName:  locationAddr,
			ImportState:   true,
			ImportStateId: "nowhere",
			ExpectError:   regexp.MustCompile(`No location is named "nowhere"`),
		}},
	})
}
