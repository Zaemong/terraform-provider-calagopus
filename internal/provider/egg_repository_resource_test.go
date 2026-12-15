package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

const eggRepoAddr = "calagopus_egg_repository.test"

// eggRepositoryConfig writes a repository with password credentials, or none when
// password is empty. The URL points nowhere: the panel's background sync fails and
// only logs it.
func eggRepositoryConfig(name, password string, version int) string {
	creds := ""
	if password != "" {
		creds = fmt.Sprintf(`
  credentials = {
    type           = "password"
    username       = "terraform"
    password_wo    = %q
    secret_version = %d
  }`, password, version)
	}
	return fmt.Sprintf(`
resource "calagopus_egg_repository" "test" {
  name           = %q
  git_repository = "https://git.example.invalid/%s.git"
  auto_sync      = true
%s
}
`, name, name, creds)
}

// eggRepositoryLifecycleSteps creates a repository with credentials, rotates the
// password with secret_version, removes the credentials, imports and looks it up.
// checkSecret, if not nil, checks the secret the panel received.
func eggRepositoryLifecycleSteps(name string, checkSecret func(want string) resource.TestCheckFunc) []resource.TestStep {
	if checkSecret == nil {
		checkSecret = func(string) resource.TestCheckFunc {
			return func(*terraform.State) error { return nil }
		}
	}
	return []resource.TestStep{
		{
			Config: eggRepositoryConfig(name, "secret-1", 1),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(eggRepoAddr, "id", uuidRegexp),
				resource.TestCheckResourceAttr(eggRepoAddr, "auto_sync", "true"),
				resource.TestCheckResourceAttr(eggRepoAddr, "credentials.type", "password"),
				resource.TestCheckResourceAttr(eggRepoAddr, "credentials.username", "terraform"),
				resource.TestCheckResourceAttr(eggRepoAddr, "credentials.secret_version", "1"),
				resource.TestCheckNoResourceAttr(eggRepoAddr, "credentials.password_wo"),
				checkSecret("secret-1"),
			),
		},
		{
			// Changing only a write-only value is invisible to Terraform.
			Config: eggRepositoryConfig(name, "secret-2", 1),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: checkSecret("secret-1"),
		},
		{
			// Bumping secret_version sends it.
			Config: eggRepositoryConfig(name, "secret-2", 2),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(eggRepoAddr, plancheck.ResourceActionUpdate),
				},
			},
			Check: checkSecret("secret-2"),
		},
		{
			Config: eggRepositoryConfig(name, "", 0),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(eggRepoAddr, "credentials"),
				checkSecret(""),
			),
		},
		{ResourceName: eggRepoAddr, ImportState: true, ImportStateVerify: true},
		{ResourceName: eggRepoAddr, ImportState: true, ImportStateId: name, ImportStateVerify: true},
		{
			Config: eggRepositoryConfig(name, "", 0) + `
data "calagopus_egg_repository" "test" {
  name = calagopus_egg_repository.test.name
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair("data.calagopus_egg_repository.test", "id", eggRepoAddr, "id"),
				resource.TestCheckResourceAttr("data.calagopus_egg_repository.test", "credentials_type", "none"),
			),
		},
	}
}

func TestEggRepository_fake(t *testing.T) {
	f := useFakePanel(t)
	checkSecret := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			e := f.eggRepositoryByName("tf-test")
			if e == nil {
				return fmt.Errorf("egg repository not found in the panel")
			}
			if e.secrets.Password != want {
				return fmt.Errorf("panel has password %q, want %q", e.secrets.Password, want)
			}
			if want == "" && e.secrets.Type != client.CredentialsNone {
				return fmt.Errorf("panel has credentials of type %q, want none", e.secrets.Type)
			}
			return nil
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    eggRepositoryLifecycleSteps("tf-test", checkSecret),
	})
}

func TestAccEggRepository(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    eggRepositoryLifecycleSteps(acctest.RandomWithPrefix("tf-acc"), nil),
	})
}

// The panel stores SSH host keys without their comment. Keeping the configured
// spelling avoids a diff on every plan.
func TestEggRepository_fakeSSHHostKeyComment(t *testing.T) {
	useFakePanel(t)
	const config = `
resource "calagopus_egg_repository" "test" {
  name           = "ssh"
  git_repository = "git@git.example.invalid:eggs.git"
  ssh_host_key   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl git.example.invalid"
  credentials = {
    type           = "private_key"
    username       = "git"
    private_key_wo = "not checked by the fake panel"
  }
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.TestCheckResourceAttr(eggRepoAddr, "ssh_host_key",
					"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl git.example.invalid"),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestEggRepository_validateConfig(t *testing.T) {
	useFakePanel(t)
	tests := []struct {
		name, body, want string
	}{
		{
			"password missing",
			`credentials = { type = "password", username = "u" }`,
			`credentials of type password need password_wo`,
		},
		{
			"private key on password type",
			`credentials = { type = "password", username = "u", password_wo = "p", private_key_wo = "k" }`,
			`credentials of type password do not use private_key_wo`,
		},
		{
			"unknown type",
			`credentials = { type = "token", username = "u" }`,
			`value must be one of`,
		},
		{
			"host key on https",
			`ssh_host_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"`,
			`ssh_host_key is only used with SSH repositories`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories,
				Steps: []resource.TestStep{{
					Config: fmt.Sprintf(`
resource "calagopus_egg_repository" "test" {
  name           = "invalid"
  git_repository = "https://git.example.invalid/eggs.git"
  %s
}
`, tt.body),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tt.want),
				}},
			})
		})
	}
}
