package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	oauthAddr   = "calagopus_oauth_provider.test"
	mappingAddr = "calagopus_oauth_provider_mapping.test"
)

func oauthConfig(name, body, mapping string) string {
	return fmt.Sprintf(`
resource "calagopus_role" "test" {
  name = %[1]q
}

resource "calagopus_oauth_provider" "test" {
  name            = %[1]q
  client_id       = "terraform-client"
  auth_url        = "https://id.example.com/authorize"
  token_url       = "https://id.example.com/token"
  info_url        = "https://id.example.com/userinfo"
  identifier_path = "$.sub"
%[2]s
}

resource "calagopus_oauth_provider_mapping" "test" {
  oauth_provider_uuid = calagopus_oauth_provider.test.id
%[3]s
}
`, name, body, mapping)
}

// checkClientSecret checks the secret the panel holds.
func checkClientSecret(t *testing.T, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		p, err := accClient(t).GetOAuthProvider(context.Background(), s.RootModule().Resources[oauthAddr].Primary.ID)
		if err != nil {
			return err
		}
		if p.ClientSecret == nil || *p.ClientSecret != want {
			return fmt.Errorf("client secret in the panel is %v, want %q", p.ClientSecret, want)
		}
		return nil
	}
}

func TestAccOAuthProvider(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	var id, mappingID string
	matcher := `
  matcher_json = jsonencode({ type = "field_equals", path = "$.email", equals = "admin@example.com" })
  role         = { role_uuid = calagopus_role.test.id }
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t); testAccSessionPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      oauthConfig(name, `  icon = "not an icon"`, matcher),
				ExpectError: wrappedText("must be an icon identifier"),
			},
			{
				Config: oauthConfig(name, `
  client_secret_wo = "secret-one"
  scopes           = ["openid", "email"]
  email_path       = "$.email"
`, matcher),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(oauthAddr, &id),
					sameID(mappingAddr, &mappingID),
					resource.TestCheckResourceAttr(oauthAddr, "enabled", "true"),
					resource.TestCheckResourceAttr(oauthAddr, "login_viewable", "true"),
					resource.TestCheckResourceAttr(oauthAddr, "user_manageable", "true"),
					resource.TestCheckResourceAttr(oauthAddr, "scopes.#", "2"),
					resource.TestCheckResourceAttr(oauthAddr, "scopes.1", "email"),
					resource.TestCheckNoResourceAttr(oauthAddr, "client_secret_wo"),
					resource.TestCheckNoResourceAttr(oauthAddr, "info_urls.%"),
					checkClientSecret(t, "secret-one"),
					resource.TestCheckResourceAttr(mappingAddr, "role.revoke_unmatched", "false"),
					resource.TestCheckResourceAttrPair(mappingAddr, "role.role_uuid", "calagopus_role.test", "id"),
				),
			},
			{
				// Changes an API key may make, and a nested matcher.
				Config: oauthConfig(name, `
  client_secret_wo = "secret-one"
  scopes           = ["openid", "email"]
  email_path       = "$.email"
  description      = "Lab sign-in"
  icon             = "fontawesome:solid:key"
  pkce             = true
`, `
  name = "admins"
  matcher_json = jsonencode({
    type = "and"
    matchers = [
      { type = "scopes", scopes = ["email"] },
      { type = "not", matcher = { type = "field_ends_with", path = "$.email", ends_with = "@spam.example" } },
    ]
  })
  role = {
    role_uuid        = calagopus_role.test.id
    revoke_unmatched = true
  }
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(oauthAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(mappingAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(oauthAddr, &id),
					sameID(mappingAddr, &mappingID),
					resource.TestCheckResourceAttr(oauthAddr, "pkce", "true"),
					resource.TestCheckResourceAttr(oauthAddr, "icon", "fontawesome:solid:key"),
					resource.TestCheckResourceAttr(mappingAddr, "name", "admins"),
					resource.TestCheckResourceAttr(mappingAddr, "role.revoke_unmatched", "true"),
				),
			},
			{
				// Changes that need the session, and a new secret.
				Config: oauthConfig(name, `
  client_secret_wo        = "secret-two"
  client_secret_version   = 2
  scopes                  = ["openid"]
  info_urls               = { groups = "https://id.example.com/groups" }
  login_bypass_two_factor = true
  api_linkable            = true
`, matcher),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(oauthAddr, &id),
					resource.TestCheckResourceAttr(oauthAddr, "login_bypass_two_factor", "true"),
					resource.TestCheckResourceAttr(oauthAddr, "api_linkable", "true"),
					resource.TestCheckResourceAttr(oauthAddr, "scopes.#", "1"),
					resource.TestCheckResourceAttr(oauthAddr, "info_urls.groups", "https://id.example.com/groups"),
					resource.TestCheckNoResourceAttr(oauthAddr, "description"),
					resource.TestCheckNoResourceAttr(oauthAddr, "email_path"),
					resource.TestCheckNoResourceAttr(mappingAddr, "name"),
					checkClientSecret(t, "secret-two"),
				),
			},
			{
				ResourceName:            oauthAddr,
				ImportState:             true,
				ImportStateId:           name,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"client_secret_version"},
			},
			{
				ResourceName:      mappingAddr,
				ImportState:       true,
				ImportStateIdFunc: func(*terraform.State) (string, error) { return name + "/" + mappingID, nil },
				ImportStateVerify: true,
			},
		},
	})
}
