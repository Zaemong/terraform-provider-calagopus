package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

const settingsAddr = "calagopus_settings.test"

// panelSettings returns the panel's current settings, for checks.
type panelSettings func() (client.Settings, error)

// expectSetting checks one value in the panel. want is compared as JSON, so
// numbers can be given as ints.
func expectSetting(get panelSettings, group, field string, want any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		s, err := get()
		if err != nil {
			return err
		}
		got, _ := json.Marshal(s.Group(group)[field])
		w, _ := json.Marshal(want)
		if string(got) != string(w) {
			return fmt.Errorf("panel %s.%s = %s, want %s", group, field, got, w)
		}
		return nil
	}
}

// settingsConfig is a calagopus_settings with captcha and a release token. An
// empty captchaType leaves the captcha out.
func settingsConfig(name, banner string, retentionCount int, captchaType, secret string, version int) string {
	captcha := ""
	switch captchaType {
	case "":
	case "none":
		captcha = `
  captcha = {
    type = "none"
  }`
	default:
		captcha = fmt.Sprintf(`
  captcha = {
    type           = %q
    site_key       = "site-key"
    secret_key_wo  = %q
    secret_version = %d
  }`, captchaType, secret, version)
	}
	return fmt.Sprintf(`
resource "calagopus_settings" "test" {
  app = {
    name                     = %q
    banner                   = %q
    session_duration_seconds = 86400
  }
  metadata = {
    theme_color    = "#112233"
    pwa_categories = ["games", "utilities"]
  }
  server = {
    max_subuser_count = 7
    trash = {
      retention_seconds = 3600
      usage_threshold   = 80
    }
  }
  activity = {
    admin_log_retention_count = %d
  }
  ratelimits = {
    limits = {
      client = { hits = 1000, window_seconds = 30 }
    }
    exempt_ips = ["10.0.0.1", "192.168.0.0/24"]
  }
  updates = {
    wings_release_token_wo = "token-%d"
    secret_version         = %d
  }
%s
}
`, name, banner, retentionCount, version, version, captcha)
}

func settingsLifecycleSteps(get panelSettings) []resource.TestStep {
	return []resource.TestStep{
		{
			Config: settingsConfig("tf-acc-panel", "/banner.png", 1000, "turnstile", "secret-1", 1),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(settingsAddr, "id", "settings"),
				resource.TestCheckResourceAttr(settingsAddr, "app.name", "tf-acc-panel"),
				resource.TestCheckNoResourceAttr(settingsAddr, "app.language"),
				resource.TestCheckResourceAttr(settingsAddr, "server.trash.retention_seconds", "3600"),
				resource.TestCheckResourceAttr(settingsAddr, "ratelimits.limits.client.hits", "1000"),
				resource.TestCheckTypeSetElemAttr(settingsAddr, "ratelimits.exempt_ips.*", "10.0.0.1"),
				resource.TestCheckNoResourceAttr(settingsAddr, "captcha.secret_key_wo"),
				expectSetting(get, "app", "name", "tf-acc-panel"),
				expectSetting(get, "server", "trash", map[string]int{"retention": 3600, "usage_threshold": 80}),
				expectSetting(get, "ratelimits", "client", map[string]int{"hits": 1000, "window_seconds": 30}),
				// The panel stores 10.0.0.1 as a /32 network; Terraform keeps the spelling.
				expectSetting(get, "ratelimits", "exempt_ips", []string{"10.0.0.1/32", "192.168.0.0/24"}),
				expectSetting(get, "activity", "admin_log_retention_count", 1000),
				expectSetting(get, "captcha_provider", "secret_key", "secret-1"),
				expectSetting(get, "updates", "wings_release_token", "token-1"),
			),
		},
		{
			// A write-only value alone does not change the plan.
			Config: settingsConfig("tf-acc-panel", "/banner.png", 1000, "turnstile", "secret-2", 1),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: expectSetting(get, "captcha_provider", "secret_key", "secret-1"),
		},
		{
			// secret_version sends the secrets again. "" and 0 clear the nullable fields.
			Config: settingsConfig("tf-acc-panel", "", 0, "turnstile", "secret-2", 2),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(settingsAddr, "app.banner", ""),
				resource.TestCheckResourceAttr(settingsAddr, "activity.admin_log_retention_count", "0"),
				expectSetting(get, "app", "banner", nil),
				expectSetting(get, "activity", "admin_log_retention_count", nil),
				expectSetting(get, "captcha_provider", "secret_key", "secret-2"),
				expectSetting(get, "updates", "wings_release_token", "token-2"),
			),
		},
		{
			// The captcha stays off for the session login of the other tests.
			Config: settingsConfig("tf-acc-panel", "", 0, "none", "", 2),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(settingsAddr, "captcha.type", "none"),
				resource.TestCheckNoResourceAttr(settingsAddr, "captcha.site_key"),
				expectSetting(get, "captcha_provider", "type", "none"),
			),
		},
	}
}

func TestSettings_fake(t *testing.T) {
	f := useFakePanel(t)
	get := func() (client.Settings, error) {
		var s client.Settings
		f.lock(func() { s = f.settings })
		return s, nil
	}
	steps := settingsLifecycleSteps(get)
	cfg := steps[len(steps)-1].Config
	steps = append(steps,
		resource.TestStep{
			// A setting Terraform does not manage can change in the panel.
			PreConfig: func() { f.setSetting("app", "registration_enabled", false) },
			Config:    cfg,
			PlanOnly:  true,
		},
		resource.TestStep{
			// A managed setting changed in the panel shows as drift.
			PreConfig:          func() { f.setSetting("app", "name", "changed in the panel") },
			Config:             cfg,
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
		},
		resource.TestStep{
			// Removing a group stops managing it; the panel keeps its values.
			Config: `resource "calagopus_settings" "test" {}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(settingsAddr, "app"),
				expectSetting(get, "server", "max_subuser_count", 7),
			),
		},
	)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    steps,
		CheckDestroy: func(*terraform.State) error {
			// Destroying the resource leaves the settings in the panel.
			if got := f.setting("server", "max_subuser_count"); got != json.Number("7") {
				return fmt.Errorf("max_subuser_count = %v after destroy, want 7", got)
			}
			return nil
		},
	})
}

func TestSettings_fakeFriendlyCaptcha(t *testing.T) {
	f := useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
resource "calagopus_settings" "test" {
  captcha = {
    type          = "friendly_captcha"
    site_key      = "site"
    secret_key_wo = "api-key"
  }
}
`,
			Check: func(*terraform.State) error {
				var c map[string]any
				f.lock(func() { c = f.settings.Group("captcha_provider") })
				if c["api_key"] != "api-key" || c["secret_key"] != nil {
					return fmt.Errorf("captcha_provider = %v, want the secret in api_key", c)
				}
				return nil
			},
		}},
	})
}

func TestSettings_validateConfig(t *testing.T) {
	useFakePanel(t)
	tests := []struct {
		name, body, err string
	}{
		{"captcha secret missing", `captcha = { type = "turnstile", site_key = "s" }`,
			`captcha.secret_key_wo is required when captcha.type is "turnstile"`},
		{"captcha field of another type", `captcha = { type = "none", site_key = "s" }`,
			`captcha.site_key is not used when captcha.type is "none"`},
		{"recaptcha needs v3", `captcha = { type = "recaptcha", site_key = "s", secret_key_wo = "k" }`,
			`captcha.v3 is required`},
		{"unknown rate limit", `ratelimits = { limits = { nope = { hits = 1, window_seconds = 1 } } }`,
			`value must be one of`},
		{"bad color", `metadata = { theme_color = "red" }`, `must be a color`},
		{"session out of range", `app = { session_duration_seconds = 10 }`, `between 60 and 31536000`},
		{"trash needs both", `server = { trash = { retention_seconds = 1 } }`, `usage_threshold`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories,
				Steps: []resource.TestStep{{
					Config:      fmt.Sprintf("resource \"calagopus_settings\" \"test\" {\n  %s\n}\n", tt.body),
					PlanOnly:    true,
					ExpectError: wrappedText(tt.err),
				}},
			})
		})
	}
}

// accSettings reads the panel's settings with the acceptance test API key.
func accSettings(t *testing.T) panelSettings {
	return func() (client.Settings, error) {
		c, err := client.New(os.Getenv(envURL), os.Getenv(envAPIKey))
		if err != nil {
			return nil, err
		}
		return c.GetSettings(context.Background())
	}
}

func TestAccSettings(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    settingsLifecycleSteps(accSettings(t)),
	})
}
