package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

const sessionSettingsAddr = "calagopus_session_settings.test"

// useFakeSession adds the fake administrator's login to the provider's environment.
func useFakeSession(t *testing.T) {
	t.Setenv(envUsername, fakeUsername)
	t.Setenv(envPassword, fakePassword)
	t.Setenv(envTOTPSecret, fakeTOTPSecret)
}

// sessionSettingsConfig sets the panel URLs, two-factor and the mail transport.
// mail is the body of the mail block.
func sessionSettingsConfig(panelURL, requirement, mail string) string {
	return fmt.Sprintf(`
resource "calagopus_session_settings" "test" {
  app = {
    url                         = %q
    additional_urls             = ["http://localhost:18000"]
    two_factor_requirement      = %q
    two_factor_accepted_methods = ["totp", "security_key"]
  }
  webauthn = {
    rp_id     = "127.0.0.1"
    rp_origin = %q
  }
  mail = {
%s
  }
}
`, panelURL, requirement, panelURL, mail)
}

const (
	filesystemMail = `
    type         = "filesystem"
    path         = "/tmp/tf-acc-mail"
    from_address = "panel@example.invalid"`
	noMail = `
    type = "none"`
)

func smtpMail(password string, version int) string {
	return fmt.Sprintf(`
    type           = "smtp"
    host           = "smtp.example.invalid"
    port           = 587
    tls_mode       = "start_tls"
    username_wo    = "mailer"
    password_wo    = %q
    secret_version = %d
    from_address   = "panel@example.invalid"
    from_name      = "Terraform"`, password, version)
}

func sessionSettingsLifecycleSteps(panelURL string, get panelSettings) []resource.TestStep {
	return []resource.TestStep{
		{
			Config: sessionSettingsConfig(panelURL, "admins", filesystemMail),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(sessionSettingsAddr, "id", "session_settings"),
				resource.TestCheckResourceAttr(sessionSettingsAddr, "app.url", panelURL),
				resource.TestCheckResourceAttr(sessionSettingsAddr, "mail.type", "filesystem"),
				resource.TestCheckNoResourceAttr(sessionSettingsAddr, "app.password_login_enabled"),
				expectSetting(get, "app", "url", panelURL),
				expectSetting(get, "app", "additional_urls", []string{"http://localhost:18000"}),
				expectSetting(get, "app", "two_factor_requirement", "admins"),
				expectSetting(get, "webauthn", "rp_id", "127.0.0.1"),
				expectSetting(get, "mail_mode", "path", "/tmp/tf-acc-mail"),
			),
		},
		{
			Config: sessionSettingsConfig(panelURL, "admins", smtpMail("mail-secret-1", 1)),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(sessionSettingsAddr, "mail.port", "587"),
				resource.TestCheckNoResourceAttr(sessionSettingsAddr, "mail.password_wo"),
				resource.TestCheckNoResourceAttr(sessionSettingsAddr, "mail.path"),
				expectSetting(get, "mail_mode", "username", "mailer"),
				expectSetting(get, "mail_mode", "password", "mail-secret-1"),
				expectSetting(get, "mail_mode", "path", nil),
			),
		},
		{
			Config: sessionSettingsConfig(panelURL, "admins", smtpMail("mail-secret-2", 1)),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		},
		{
			Config: sessionSettingsConfig(panelURL, "admins", smtpMail("mail-secret-2", 2)),
			Check:  expectSetting(get, "mail_mode", "password", "mail-secret-2"),
		},
		{
			// The panel's own checks come back as errors.
			Config: `
resource "calagopus_session_settings" "test" {
  app = {
    password_login_enabled = false
  }
}
`,
			ExpectError: wrappedText("an enabled oauth provider is required"),
		},
		{
			// Back to the panel's defaults, for the other tests.
			Config: sessionSettingsConfig(panelURL, "none", noMail),
			Check: resource.ComposeAggregateTestCheckFunc(
				expectSetting(get, "mail_mode", "type", "none"),
				expectSetting(get, "app", "two_factor_requirement", "none"),
			),
		},
	}
}

func TestSessionSettings_fake(t *testing.T) {
	f := useFakePanel(t)
	useFakeSession(t)
	get := func() (client.Settings, error) {
		var s client.Settings
		f.lock(func() { s = f.settings })
		return s, nil
	}
	logins := func() int {
		var n int
		f.lock(func() { n = f.auth.logins })
		return n
	}
	expectLogins := func(want int) func(*terraform.State) error {
		return func(*terraform.State) error {
			if got := logins(); got != want {
				return fmt.Errorf("logins = %d, want %d", got, want)
			}
			return nil
		}
	}
	const panelURL = "http://127.0.0.1:18000"
	steps := sessionSettingsLifecycleSteps(panelURL, get)
	last := steps[len(steps)-1].Config
	steps = append(steps,
		resource.TestStep{
			// Reads use the API key, so a refresh does not log in again even
			// though the session expired.
			PreConfig: f.expireSessions,
			Config:    last,
			PlanOnly:  true,
		},
		resource.TestStep{
			PreConfig: func() {
				if got := logins(); got != 1 {
					t.Errorf("logins after refresh = %d, want 1", got)
				}
			},
			// A change needs the session. The expired one is replaced with a new login.
			Config: sessionSettingsConfig(panelURL, "admins", noMail),
			Check:  expectLogins(2),
		},
		resource.TestStep{
			Config: last,
			Check:  expectLogins(2),
		},
	)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    steps,
		// One login for the changes, and one after the sessions expired.
		CheckDestroy: expectLogins(2),
	})
}

// sessionReadSteps creates the resource with one change and plans it again.
func sessionReadSteps(f *fakePanel, wantLogins int) []resource.TestStep {
	config := sessionSettingsConfig("http://127.0.0.1:18000", "none", noMail)
	return []resource.TestStep{
		{Config: config},
		{
			// Reads after the sessions expired.
			PreConfig: f.expireSessions,
			Config:    config,
			PlanOnly:  true,
		},
		{
			Config: config,
			Check: func(*terraform.State) error {
				var n int
				f.lock(func() { n = f.auth.logins })
				if n != wantLogins {
					return fmt.Errorf("logins = %d, want %d", n, wantLogins)
				}
				return nil
			},
		},
	}
}

func TestSessionSettings_fakeWithoutAPIKey(t *testing.T) {
	f := useFakePanel(t)
	useFakeSession(t)
	t.Setenv(envAPIKey, "")
	// Without an API key every read uses the session, so the expired session
	// is replaced.
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    sessionReadSteps(f, 2),
	})
}

func TestSessionSettings_fakeKeyCannotRead(t *testing.T) {
	f := useFakePanel(t)
	useFakeSession(t)
	f.lock(func() { f.auth.keyCannotRead = true })
	// The API key lacks settings.read, so reads fall back to the session.
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    sessionReadSteps(f, 2),
	})
}

func TestSessionSettings_fakeNeedsUsername(t *testing.T) {
	useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      `resource "calagopus_session_settings" "test" { app = { url = "http://127.0.0.1:18000" } }`,
			ExpectError: wrappedText("set username and password"),
		}},
	})
}

func TestSessionSettings_validateConfig(t *testing.T) {
	useFakePanel(t)
	useFakeSession(t)
	tests := []struct {
		name, body, err string
	}{
		{"trailing slash", `app = { url = "https://gp.example.com/" }`, `without a trailing slash`},
		{"url repeated", `app = { url = "https://a.example", additional_urls = ["https://a.example"] }`,
			`The panel removes it from additional_urls`},
		{"smtp needs port", `mail = { type = "smtp", host = "h", tls_mode = "none", from_address = "a@b.c" }`,
			`mail.port is required`},
		{"s3 needs secret", `storage = { type = "s3", public_url = "https://s3", access_key_wo = "a", bucket = "b", region = "r", endpoint = "e", path_style = true }`,
			`storage.secret_key_wo is required`},
		{"filesystem mail without smtp fields", `mail = { type = "filesystem", path = "/m", from_address = "a@b.c", host = "h" }`,
			`mail.host is not used`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories,
				Steps: []resource.TestStep{{
					Config:      fmt.Sprintf("resource \"calagopus_session_settings\" \"test\" {\n  %s\n}\n", tt.body),
					PlanOnly:    true,
					ExpectError: wrappedText(tt.err),
				}},
			})
		})
	}
}

func TestAccSessionSettings(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testAccSessionPreCheck(t)
		},
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    sessionSettingsLifecycleSteps("http://127.0.0.1:18000", accSettings(t)),
	})
}
