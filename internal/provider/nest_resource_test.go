package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const nestAddr = "calagopus_nest.test"

func nestLifecycleSteps(name string) []resource.TestStep {
	renamed := name + "-renamed"
	return []resource.TestStep{
		{
			Config: fmt.Sprintf(`
resource "calagopus_nest" "test" {
  name        = %q
  author      = "terraform@example.com"
  description = "created by terraform"
}
`, name),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(nestAddr, "id", uuidRegexp),
				resource.TestCheckResourceAttr(nestAddr, "author", "terraform@example.com"),
				resource.TestCheckResourceAttr(nestAddr, "description", "created by terraform"),
			),
		},
		{
			Config: fmt.Sprintf(`
resource "calagopus_nest" "test" {
  name   = %q
  author = "ops@example.com"
}
`, renamed),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(nestAddr, plancheck.ResourceActionUpdate),
				},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(nestAddr, "name", renamed),
				resource.TestCheckResourceAttr(nestAddr, "author", "ops@example.com"),
				resource.TestCheckNoResourceAttr(nestAddr, "description"),
			),
		},
		{ResourceName: nestAddr, ImportState: true, ImportStateVerify: true},
		{ResourceName: nestAddr, ImportState: true, ImportStateId: renamed, ImportStateVerify: true},
		{
			Config: fmt.Sprintf(`
resource "calagopus_nest" "test" {
  name   = %q
  author = "ops@example.com"
}

data "calagopus_nest" "test" {
  name = calagopus_nest.test.name
}
`, renamed),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair("data.calagopus_nest.test", "id", nestAddr, "id"),
				resource.TestCheckResourceAttr("data.calagopus_nest.test", "author", "ops@example.com"),
			),
		},
	}
}

func TestNest_fake(t *testing.T) {
	useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    nestLifecycleSteps("tf-test"),
	})
}

func TestAccNest(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    nestLifecycleSteps(acctest.RandomWithPrefix("tf-acc")),
	})
}

// Destroying a nest that still has eggs fails, and the provider never asks the panel
// to delete the eggs (the fake panel fails the test if it does).
func TestNest_fakeDestroyWithEggs(t *testing.T) {
	f := useFakePanel(t)
	const withNest = `resource "calagopus_nest" "test" {
  name   = "has-eggs"
  author = "terraform@example.com"
}`
	const withoutNest = `provider "calagopus" {}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: withNest},
			{
				PreConfig:   func() { f.addEggToNest("has-eggs") },
				Config:      withoutNest,
				ExpectError: regexp.MustCompile(`Nest still has eggs`),
			},
			{
				PreConfig: func() { f.removeEggsFromNest("has-eggs") },
				Config:    withoutNest,
			},
		},
	})
}
