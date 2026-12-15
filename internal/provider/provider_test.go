package provider

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

var testProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"calagopus": providerserver.NewProtocol6WithError(New("test")()),
}

// testAccPreCheck makes sure acceptance tests have a panel to talk to.
// Run them against a throwaway panel, never a panel in use.
func testAccPreCheck(t *testing.T) {
	t.Helper()
	for _, env := range []string{envURL, envAPIKey} {
		if os.Getenv(env) == "" {
			t.Fatalf("%s must be set for acceptance tests", env)
		}
	}
}

// testAccSessionPreCheck makes sure the session login has a user to log in as.
func testAccSessionPreCheck(t *testing.T) {
	t.Helper()
	for _, env := range []string{envUsername, envPassword} {
		if os.Getenv(env) == "" {
			t.Fatalf("%s must be set for the session settings acceptance tests", env)
		}
	}
}

// useFakePanel points the provider at an in-memory fake of the panel API.
func useFakePanel(t *testing.T) *fakePanel {
	t.Helper()
	f := newFakePanel(t)
	t.Setenv(envURL, f.URL())
	t.Setenv(envAPIKey, fakeAPIKey)
	// Keep the environment of acceptance tests away from the fake.
	t.Setenv(envUsername, "")
	t.Setenv(envPassword, "")
	t.Setenv(envTOTPSecret, "")
	return f
}

// wrappedText matches text in an error that Terraform may have wrapped across
// lines.
func wrappedText(text string) *regexp.Regexp {
	words := strings.Fields(text)
	for i, w := range words {
		words[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(strings.Join(words, `\s+`))
}
