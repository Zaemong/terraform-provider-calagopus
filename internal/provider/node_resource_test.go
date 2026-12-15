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

const nodeAddr = "calagopus_node.test"

// nodeLocations declares two locations, so the node can move between them.
func nodeLocations(prefix string) string {
	return fmt.Sprintf(`
resource "calagopus_location" "a" { name = "%[1]s-a" }
resource "calagopus_location" "b" { name = "%[1]s-b" }
`, prefix)
}

// nodeLifecycleSteps creates, changes, imports, looks up and moves one node.
// The same steps run against the fake panel and, with TF_ACC=1, a real panel.
func nodeLifecycleSteps(name string) []resource.TestStep {
	renamed := name + "-renamed"
	locations := nodeLocations(name)
	return []resource.TestStep{
		{
			// The panel returns "https://wings.example.com:8443/" for this URL.
			// The configured spelling stays in state, and the plan after apply is empty.
			Config: locations + fmt.Sprintf(`
resource "calagopus_node" "test" {
  name          = %q
  location_uuid = calagopus_location.a.id
  url           = "https://Wings.Example.com:8443"
  memory        = 8192
  disk          = 10240
}
`, name),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(nodeAddr, "id", uuidRegexp),
				resource.TestCheckResourceAttr(nodeAddr, "name", name),
				resource.TestCheckResourceAttrPair(nodeAddr, "location_uuid", "calagopus_location.a", "id"),
				resource.TestCheckResourceAttr(nodeAddr, "url", "https://Wings.Example.com:8443"),
				resource.TestCheckNoResourceAttr(nodeAddr, "public_url"),
				resource.TestCheckNoResourceAttr(nodeAddr, "sftp_host"),
				resource.TestCheckNoResourceAttr(nodeAddr, "description"),
				resource.TestCheckNoResourceAttr(nodeAddr, "backup_configuration_uuid"),
				resource.TestCheckResourceAttr(nodeAddr, "sftp_port", "2022"),
				resource.TestCheckResourceAttr(nodeAddr, "memory", "8192"),
				resource.TestCheckResourceAttr(nodeAddr, "disk", "10240"),
				resource.TestCheckResourceAttr(nodeAddr, "deployment_enabled", "true"),
				resource.TestCheckResourceAttr(nodeAddr, "maintenance_enabled", "false"),
				resource.TestCheckResourceAttrSet(nodeAddr, "created"),
			),
		},
		{
			// Change everything in place, including url. The id must not change.
			Config: locations + fmt.Sprintf(`
resource "calagopus_node" "test" {
  name                = %q
  description         = "created by terraform"
  location_uuid       = calagopus_location.a.id
  url                 = "http://10.0.0.2:8080/"
  public_url          = "https://wings.example.com/"
  sftp_host           = "sftp.example.com"
  sftp_port           = 2222
  memory              = 16384
  disk                = 0
  deployment_enabled  = false
  maintenance_enabled = true
}
`, renamed),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(nodeAddr, plancheck.ResourceActionUpdate),
				},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(nodeAddr, "name", renamed),
				resource.TestCheckResourceAttr(nodeAddr, "description", "created by terraform"),
				resource.TestCheckResourceAttr(nodeAddr, "url", "http://10.0.0.2:8080/"),
				resource.TestCheckResourceAttr(nodeAddr, "public_url", "https://wings.example.com/"),
				resource.TestCheckResourceAttr(nodeAddr, "sftp_host", "sftp.example.com"),
				resource.TestCheckResourceAttr(nodeAddr, "sftp_port", "2222"),
				resource.TestCheckResourceAttr(nodeAddr, "memory", "16384"),
				resource.TestCheckResourceAttr(nodeAddr, "disk", "0"),
				resource.TestCheckResourceAttr(nodeAddr, "deployment_enabled", "false"),
				resource.TestCheckResourceAttr(nodeAddr, "maintenance_enabled", "true"),
			),
		},
		{
			ResourceName:      nodeAddr,
			ImportState:       true,
			ImportStateVerify: true,
		},
		{
			ResourceName:      nodeAddr,
			ImportState:       true,
			ImportStateId:     renamed,
			ImportStateVerify: true,
		},
		{
			// Move the node to the other location and clear the optional fields.
			Config: locations + fmt.Sprintf(`
resource "calagopus_node" "test" {
  name          = %q
  location_uuid = calagopus_location.b.id
  url           = "http://10.0.0.2:8080/"
  memory        = 16384
  disk          = 0
}

data "calagopus_node" "test" {
  name = calagopus_node.test.name
}
`, renamed),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(nodeAddr, plancheck.ResourceActionUpdate),
				},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(nodeAddr, "location_uuid", "calagopus_location.b", "id"),
				resource.TestCheckNoResourceAttr(nodeAddr, "description"),
				resource.TestCheckNoResourceAttr(nodeAddr, "public_url"),
				resource.TestCheckNoResourceAttr(nodeAddr, "sftp_host"),
				resource.TestCheckResourceAttr(nodeAddr, "sftp_port", "2022"),
				resource.TestCheckResourceAttr(nodeAddr, "deployment_enabled", "true"),
				resource.TestCheckResourceAttr(nodeAddr, "maintenance_enabled", "false"),
				resource.TestCheckResourceAttrPair("data.calagopus_node.test", "id", nodeAddr, "id"),
				resource.TestCheckResourceAttrPair("data.calagopus_node.test", "location_uuid", "calagopus_location.b", "id"),
				resource.TestCheckResourceAttr("data.calagopus_node.test", "url", "http://10.0.0.2:8080/"),
				resource.TestCheckResourceAttr("data.calagopus_node.test", "memory", "16384"),
			),
		},
	}
}

func TestNode_fake(t *testing.T) {
	useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    nodeLifecycleSteps("tf-test"),
	})
}

func TestAccNode(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    nodeLifecycleSteps(acctest.RandomWithPrefix("tf-acc")),
	})
}

func nodeConfig(url string) string {
	return nodeConfigMemory(url, 1024)
}

func nodeConfigMemory(url string, memory int) string {
	return nodeLocations("n") + fmt.Sprintf(`
resource "calagopus_node" "test" {
  name          = "node"
  location_uuid = calagopus_location.a.id
  url           = %q
  memory        = %d
  disk          = 1024
}
`, url, memory)
}

func TestNode_fakeDrift(t *testing.T) {
	f := useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: nodeConfig("https://wings.example.com:8443")},
			{
				// Someone changes the memory in the panel. Terraform puts it back.
				PreConfig: func() { f.changeNode("node", func(n *client.Node) { n.Memory = 1 }) },
				Config:    nodeConfig("https://wings.example.com:8443"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(nodeAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: func(*terraform.State) error {
					if got := f.nodeByName("node").Memory; got != 1024 {
						return fmt.Errorf("memory = %d, want 1024", got)
					}
					return nil
				},
			},
		},
	})
}

func TestNode_fakeURLNeedsReadToken(t *testing.T) {
	f := useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: nodeConfig("https://wings.example.com:8443"),
				Check: func(*terraform.State) error {
					f.lock(func() { f.noReadToken = true })
					return nil
				},
			},
			{
				// Another spelling of the same URL. Terraform plans an update because the
				// configuration text changed, but the provider does not send url, so the
				// panel does not ask for nodes.read-token.
				Config: nodeConfig("HTTPS://WINGS.EXAMPLE.COM:8443/"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(nodeAddr, plancheck.ResourceActionUpdate),
					},
				},
			},
			{
				// Other attributes change without nodes.read-token.
				Config: nodeConfigMemory("HTTPS://WINGS.EXAMPLE.COM:8443/", 2048),
			},
			{
				Config:      nodeConfig("https://other.example.com:8443"),
				ExpectError: wrappedText("nodes.read-token permission"),
			},
			{
				PreConfig: func() { f.lock(func() { f.noReadToken = false }) },
				Config:    nodeConfig("https://other.example.com:8443"),
				Check: func(*terraform.State) error {
					if got := f.nodeByName("node").URL; got != "https://other.example.com:8443/" {
						return fmt.Errorf("url = %q", got)
					}
					return nil
				},
			},
		},
	})
}

func TestNode_fakeDeleteWithServers(t *testing.T) {
	f := useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: nodeConfig("https://wings.example.com:8443")},
			{
				PreConfig:   func() { f.addServerToNode("node", 1) },
				Config:      nodeLocations("n"),
				ExpectError: regexp.MustCompile(`Node still has servers`),
			},
			{
				PreConfig: func() { f.addServerToNode("node", -1) },
				Config:    nodeLocations("n"),
				Check: func(*terraform.State) error {
					if f.nodeByName("node") != nil {
						return fmt.Errorf("node was not deleted")
					}
					return nil
				},
			},
		},
	})
}

func TestNode_fakeCreateConflict(t *testing.T) {
	useFakePanel(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: nodeConfig("https://wings.example.com:8443")},
			{
				Config: nodeConfig("https://wings.example.com:8443") + `
resource "calagopus_node" "dup" {
  name          = "node"
  location_uuid = calagopus_location.a.id
  url           = "https://wings.example.com:8443"
  memory        = 1024
  disk          = 1024
}
`,
				ExpectError: regexp.MustCompile(`terraform import`),
			},
		},
	})
}

func nodeConfigProxy(proxy string) string {
	return nodeLocations("n") + fmt.Sprintf(`
resource "calagopus_node" "test" {
  name          = "node"
  location_uuid = calagopus_location.a.id
  url           = "http://10.0.0.1:8080"
  memory        = 1024
  disk          = 1024
  %s
}
`, proxy)
}

func TestNode_fakeWingsProxy(t *testing.T) {
	f := useFakePanel(t)
	wantPublicURL := func(want func(n *client.Node) *string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			n := f.nodeByName("node")
			got, exp := n.PublicURL, want(n)
			switch {
			case got == nil && exp == nil:
				return nil
			case got == nil || exp == nil || !sameURL(*got, *exp):
				return fmt.Errorf("public_url in the panel = %v, want %v", deref(got), deref(exp))
			}
			return nil
		}
	}
	proxy := func(n *client.Node) *string {
		u := f.URL() + "/wings-proxy/" + n.UUID
		return &u
	}
	none := func(*client.Node) *string { return nil }
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				// The provider creates the node, then points public_url at the proxy.
				Config: nodeConfigProxy("wings_proxy = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(nodeAddr, "wings_proxy", "true"),
					resource.TestCheckNoResourceAttr(nodeAddr, "public_url"),
					wantPublicURL(proxy),
				),
			},
			{
				// Importing finds the proxy URL and reads it as wings_proxy = true.
				ResourceName:      nodeAddr,
				ImportState:       true,
				ImportStateId:     "node",
				ImportStateVerify: true,
				// The panel rewrites url; that is not what this test is about.
				ImportStateVerifyIgnore: []string{"url"},
			},
			{
				// Someone changes public_url in the panel. Terraform puts the proxy back.
				PreConfig: func() {
					f.changeNode("node", func(n *client.Node) {
						u := "https://elsewhere.example.com/"
						n.PublicURL = &u
					})
				},
				Config: nodeConfigProxy("wings_proxy = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(nodeAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: wantPublicURL(proxy),
			},
			{
				// Turning the proxy off clears public_url.
				Config: nodeConfigProxy(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(nodeAddr, "wings_proxy", "false"),
					resource.TestCheckNoResourceAttr(nodeAddr, "public_url"),
					wantPublicURL(none),
				),
			},
			{
				// And turning it on again sets it on the existing node.
				Config: nodeConfigProxy("wings_proxy = true"),
				Check:  wantPublicURL(proxy),
			},
			{
				// The data source shows the proxy URL itself.
				Config: nodeConfigProxy("wings_proxy = true") + `
data "calagopus_node" "test" { name = calagopus_node.test.name }
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.calagopus_node.test", "wings_proxy", "true"),
					resource.TestCheckResourceAttrSet("data.calagopus_node.test", "public_url"),
				),
			},
		},
	})
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

func TestNode_validateConfig(t *testing.T) {
	useFakePanel(t)
	for name, tc := range map[string]struct{ attrs, want string }{
		"ftp url":        {`url = "ftp://wings.example.com"`, "must be an http:// or https:// URL"},
		"no scheme":      {`url = "wings.example.com:8080"`, "must be an http:// or https:// URL"},
		"bad public url": {`url = "https://a.example.com"` + "\n" + `public_url = "wings"`, "must be an http:// or https:// URL"},
		"port zero":      {`url = "https://a.example.com"` + "\n" + `sftp_port = 0`, "between 1 and 65535"},
		"negative disk":  {`url = "https://a.example.com"` + "\n" + `disk = -1`, "at least 0"},
		"bad location":   {`url = "https://a.example.com"` + "\n" + `location_uuid = "nowhere"`, "must be a UUID"},
		"proxy and public url": {
			`url = "https://a.example.com"` + "\n" + `wings_proxy = true` + "\n" + `public_url = "https://b.example.com"`,
			"public_url cannot be set when wings_proxy is true",
		},
	} {
		t.Run(name, func(t *testing.T) {
			location := `location_uuid = "00000000-0000-4000-8000-000000000001"`
			if regexp.MustCompile(`location_uuid`).MatchString(tc.attrs) {
				location = ""
			}
			disk := "disk = 1"
			if regexp.MustCompile(`disk`).MatchString(tc.attrs) {
				disk = ""
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories,
				Steps: []resource.TestStep{{
					Config: fmt.Sprintf(`
resource "calagopus_node" "test" {
  name   = "node"
  memory = 1
  %s
  %s
  %s
}
`, location, disk, tc.attrs),
					PlanOnly:    true,
					ExpectError: wrappedText(tc.want),
				}},
			})
		})
	}
}

func TestSameURL(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"https://wings.example.com", "https://wings.example.com/", true},
		{"https://Wings.Example.com:443", "https://wings.example.com/", true},
		{"HTTP://10.0.0.2:80", "http://10.0.0.2/", true},
		{"https://wings.example.com:8443", "https://wings.example.com:8443/", true},
		{"http://[::1]:8080", "http://[::1]:8080/", true},
		{"https://wings.example.com/path", "https://wings.example.com/path/", false},
		{"https://wings.example.com:8443", "https://wings.example.com:8080/", false},
		{"http://wings.example.com", "https://wings.example.com/", false},
		{"not a url", "not a url", true},
		{"not a url", "https://wings.example.com/", false},
	} {
		if got := sameURL(tc.a, tc.b); got != tc.want {
			t.Errorf("sameURL(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
