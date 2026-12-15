package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const userAddr = "calagopus_user.test"

func userConfig(name, body string) string {
	return fmt.Sprintf(`
resource "calagopus_role" "test" {
  name               = %[1]q
  admin_permissions  = []
  server_permissions = []
}

resource "calagopus_user" "test" {
  username = %[1]q
%[2]s
}
`, name, body)
}

func TestAccUser(t *testing.T) {
	name := "tf_acc_" + acctest.RandString(8)
	email := name + "@example.com"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t); testAccSessionPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				// A plain user, made with the API key.
				Config: userConfig(name, fmt.Sprintf(`
  email       = %q
  name_first  = "Terra"
  password_wo = "correct-horse-battery"
`, email)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(userAddr, "id", uuidRegexp),
					resource.TestCheckResourceAttr(userAddr, "username", name),
					resource.TestCheckResourceAttr(userAddr, "email", email),
					resource.TestCheckResourceAttr(userAddr, "name_first", "Terra"),
					resource.TestCheckNoResourceAttr(userAddr, "name_last"),
					resource.TestCheckNoResourceAttr(userAddr, "role_uuid"),
					resource.TestCheckNoResourceAttr(userAddr, "password_wo"),
					resource.TestCheckResourceAttr(userAddr, "admin", "false"),
					resource.TestCheckResourceAttr(userAddr, "frozen", "false"),
					resource.TestCheckResourceAttr(userAddr, "suspended", "false"),
					resource.TestCheckResourceAttr(userAddr, "language", "en"),
					resource.TestCheckResourceAttr(userAddr, "totp_enabled", "false"),
				),
			},
			{
				// Fields the API key may change.
				Config: userConfig(name, fmt.Sprintf(`
  email       = %q
  name_last   = "Form"
  external_id = %q
  frozen      = true
  language    = "ja"
  password_wo = "correct-horse-battery"
`, email, name)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(userAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(userAddr, "name_first"),
					resource.TestCheckResourceAttr(userAddr, "name_last", "Form"),
					resource.TestCheckResourceAttr(userAddr, "external_id", name),
					resource.TestCheckResourceAttr(userAddr, "frozen", "true"),
					resource.TestCheckResourceAttr(userAddr, "language", "ja"),
				),
			},
			{
				// Role, email and password need the session.
				Config: userConfig(name, fmt.Sprintf(`
  email            = "new-%s"
  role_uuid        = calagopus_role.test.id
  password_wo      = "another-horse-battery"
  password_version = 2
`, email)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddr, "email", "new-"+email),
					resource.TestCheckResourceAttrPair(userAddr, "role_uuid", "calagopus_role.test", "id"),
					resource.TestCheckResourceAttr(userAddr, "password_version", "2"),
					resource.TestCheckNoResourceAttr(userAddr, "external_id"),
				),
			},
			{
				ResourceName:            userAddr,
				ImportState:             true,
				ImportStateId:           name,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password_version"},
			},
			{
				// An administrator can only be changed and deleted with the session.
				Config: userConfig(name, fmt.Sprintf(`
  email = "new-%s"
  admin = true
`, email)) + `
data "calagopus_user" "test" {
  username = calagopus_user.test.username
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddr, "admin", "true"),
					resource.TestCheckNoResourceAttr(userAddr, "role_uuid"),
					resource.TestCheckResourceAttrPair("data.calagopus_user.test", "id", userAddr, "id"),
					resource.TestCheckResourceAttr("data.calagopus_user.test", "admin", "true"),
					resource.TestCheckResourceAttr("data.calagopus_user.test", "email", "new-"+email),
				),
			},
			{
				Config: userConfig(name, fmt.Sprintf(`
  email     = "new-%s"
  admin     = true
  name_last = "Admin"
`, email)),
				Check: resource.TestCheckResourceAttr(userAddr, "name_last", "Admin"),
			},
		},
	})
}
