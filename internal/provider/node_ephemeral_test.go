package provider

import (
	"encoding/base64"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// echoProviderFactories adds the echo provider, which copies an ephemeral value
// into the state of echo.test so the test can look at it.
var echoProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"calagopus": testProviderFactories["calagopus"],
	"echo":      echoprovider.NewProviderServer(),
}

var ephemeralVersionChecks = []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_10_0)}

const missingNodeUUID = "00000000-0000-4000-8000-999999999999"

func echoConfig(data string) string {
	return echoConfigNamed("test", data)
}

// echoConfigNamed names the echo resource. The echo provider sets data only when
// it creates the resource, so a step that changes the data needs a new name.
func echoConfigNamed(name, data string) string {
	return fmt.Sprintf(`
provider "echo" {
  data = %s
}

resource "echo" %q {}
`, data, name)
}

// nodeEphemeralConfig opens both ephemeral resources for calagopus_node.test.
func nodeEphemeralConfig(name, echoName, configArgs string) string {
	return testNode(name, "https://wings.example.com:8443") + fmt.Sprintf(`
ephemeral "calagopus_node_token" "test" {
  node_uuid = calagopus_node.test.id
}

ephemeral "calagopus_node_configuration" "test" {
  node_uuid = calagopus_node.test.id
  %s
}
`, configArgs) + echoConfigNamed(echoName, `{
    token  = ephemeral.calagopus_node_token.test
    config = ephemeral.calagopus_node_configuration.test
  }`)
}

// echoed returns the attributes of echo.<echoName> under data.<prefix>.
func echoed(s *terraform.State, echoName, prefix string) (map[string]string, error) {
	rs, ok := s.RootModule().Resources["echo."+echoName]
	if !ok {
		return nil, fmt.Errorf("echo.%s not in state", echoName)
	}
	out := map[string]string{}
	for k, v := range rs.Primary.Attributes {
		if rest, ok := strings.CutPrefix(k, "data."+prefix+"."); ok {
			out[rest] = v
		}
	}
	return out, nil
}

// checkNodeEphemeral checks the token and the configuration against the node.
// remoteAttr is the remote attribute: the configured value, or the default origin.
// An empty remote stands for the default, the origin of the provider URL.
func checkNodeEphemeral(echoName, remoteAttr, remote, apiPort, sftpPort string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if remote == "" {
			o, err := urlOrigin(os.Getenv(envURL))
			if err != nil {
				return err
			}
			remote, remoteAttr = o, o
		}
		node, ok := s.RootModule().Resources[nodeAddr]
		if !ok {
			return fmt.Errorf("%s not in state", nodeAddr)
		}
		nodeID := node.Primary.ID
		tok, err := echoed(s, echoName, "token")
		if err != nil {
			return err
		}
		cfg, err := echoed(s, echoName, "config")
		if err != nil {
			return err
		}
		if tok["node_uuid"] != nodeID {
			return fmt.Errorf("token node_uuid = %q, want %q", tok["node_uuid"], nodeID)
		}
		if tok["token_id"] == "" || tok["token"] == "" {
			return fmt.Errorf("empty token: %v", tok)
		}
		if cfg["token_id"] != tok["token_id"] || cfg["token"] != tok["token"] {
			return fmt.Errorf("the configuration has another token than calagopus_node_token")
		}
		want := fmt.Sprintf(`uuid: %q
token_id: %q
token: %q
api:
  port: %s
  disable_openapi_docs: true
  upload_limit: 0
system:
  sftp:
    bind_port: %s
remote: %q
`, nodeID, tok["token_id"], tok["token"], apiPort, sftpPort, remote)
		if cfg["config_yaml"] != want {
			return fmt.Errorf("config_yaml =\n%s\nwant\n%s", cfg["config_yaml"], want)
		}
		wantCmd := "calagopus-wings configure --join-data " + base64.StdEncoding.EncodeToString([]byte(want))
		if cfg["join_command"] != wantCmd {
			return fmt.Errorf("join_command = %q, want %q", cfg["join_command"], wantCmd)
		}
		for k, v := range map[string]string{"remote": remoteAttr, "api_port": apiPort, "sftp_port": sftpPort} {
			if cfg[k] != v {
				return fmt.Errorf("%s = %q, want %q", k, cfg[k], v)
			}
		}
		return nil
	}
}

func nodeEphemeralSteps(name string) []resource.TestStep {
	return []resource.TestStep{
		{
			Config: `
ephemeral "calagopus_node_token" "test" {
  node_uuid = "not-a-uuid"
}
` + echoConfig("ephemeral.calagopus_node_token.test"),
			ExpectError: regexp.MustCompile(`must be a UUID`),
		},
		{
			Config: fmt.Sprintf(`
ephemeral "calagopus_node_configuration" "test" {
  node_uuid = %q
  api_port  = 0
}
`, missingNodeUUID) + echoConfig("ephemeral.calagopus_node_configuration.test"),
			ExpectError: regexp.MustCompile(`api_port`),
		},
		{
			Config: fmt.Sprintf(`
ephemeral "calagopus_node_configuration" "test" {
  node_uuid = %q
  remote    = "ftp://panel.example.com"
}
`, missingNodeUUID) + echoConfig("ephemeral.calagopus_node_configuration.test"),
			ExpectError: wrappedText("must be an http:// or https:// URL with a host"),
		},
		{
			Config: fmt.Sprintf(`
ephemeral "calagopus_node_token" "test" {
  node_uuid = %q
}
`, missingNodeUUID) + echoConfig("ephemeral.calagopus_node_token.test"),
			ExpectError: wrappedText(fmt.Sprintf("No node has UUID %q.", missingNodeUUID)),
		},
		{
			Config: fmt.Sprintf(`
ephemeral "calagopus_node_configuration" "test" {
  node_uuid = %q
}
`, missingNodeUUID) + echoConfig("ephemeral.calagopus_node_configuration.test"),
			ExpectError: wrappedText(fmt.Sprintf("No node has UUID %q.", missingNodeUUID)),
		},
		{
			// Defaults: the provider URL, the port in the node URL and the node's sftp_port.
			Config: nodeEphemeralConfig(name, "defaults", ""),
			Check:  checkNodeEphemeral("defaults", "", "", "8443", "2022"),
		},
		{
			Config: nodeEphemeralConfig(name, "overrides", `
  remote    = "HTTPS://Panel.Example.com:443/some/path"
  api_port  = 8080
  sftp_port = 2222
`),
			Check: checkNodeEphemeral("overrides", "HTTPS://Panel.Example.com:443/some/path", "https://panel.example.com", "8080", "2222"),
		},
	}
}

func TestNodeEphemeral_fake(t *testing.T) {
	useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   ephemeralVersionChecks,
		ProtoV6ProviderFactories: echoProviderFactories,
		Steps:                    nodeEphemeralSteps("tf-test"),
	})
}

func TestAccNodeEphemeral(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		TerraformVersionChecks:   ephemeralVersionChecks,
		ProtoV6ProviderFactories: echoProviderFactories,
		Steps:                    nodeEphemeralSteps(acctest.RandomWithPrefix("tf-acc")),
	})
}

func TestNodeEphemeral_fakeNoReadToken(t *testing.T) {
	f := useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   ephemeralVersionChecks,
		ProtoV6ProviderFactories: echoProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testNode("node", "https://wings.example.com:8443"),
				Check: func(*terraform.State) error {
					f.lock(func() { f.noReadToken = true })
					return nil
				},
			},
			{
				Config: testNode("node", "https://wings.example.com:8443") + `
ephemeral "calagopus_node_token" "test" {
  node_uuid = calagopus_node.test.id
}
` + echoConfig("ephemeral.calagopus_node_token.test"),
				ExpectError: wrappedText("needs the nodes.read and nodes.read-token admin permissions"),
			},
			{
				PreConfig: func() { f.lock(func() { f.noReadToken = false }) },
				Config:    testNode("node", "https://wings.example.com:8443"),
			},
		},
	})
}

func TestURLOrigin(t *testing.T) {
	for in, want := range map[string]string{
		"https://Panel.Example.com/":          "https://panel.example.com",
		"https://panel.example.com:443/x?y=1": "https://panel.example.com",
		"http://panel.example.com:80":         "http://panel.example.com",
		"http://127.0.0.1:18000":              "http://127.0.0.1:18000",
		"https://[::1]:8443/":                 "https://[::1]:8443",
	} {
		got, err := urlOrigin(in)
		if err != nil || got != want {
			t.Errorf("urlOrigin(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"panel.example.com", "ftp://panel.example.com", "https://"} {
		if _, err := urlOrigin(in); err == nil {
			t.Errorf("urlOrigin(%q) succeeded, want an error", in)
		}
	}
}

func TestExplicitPortOr(t *testing.T) {
	for in, want := range map[string]int64{
		"https://wings.example.com:8443/": 8443,
		"https://wings.example.com/":      8080,
		"http://10.0.0.2:8080/":           8080,
		"not a url\x7f":                   8080,
	} {
		if got := explicitPortOr(in, wingsDefaultPort); got != want {
			t.Errorf("explicitPortOr(%q) = %d, want %d", in, got, want)
		}
	}
}
