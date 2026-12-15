package provider

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const serverAddr = "calagopus_server.test"

// envWingsHost is the host name the test panel uses to reach this machine.
// Docker Desktop provides host.docker.internal; testenv/compose.yml maps it on
// Linux too.
const envWingsHost = "CALAGOPUS_TEST_WINGS_HOST"

// fakeWings stands in for Wings on the test node. The panel calls Wings when it
// creates, changes and deletes a server, and expects a msgpack body; an empty
// msgpack map (0x80) decodes into every response the panel reads.
type fakeWings struct {
	mu       sync.Mutex
	requests []string
}

func startFakeWings(t *testing.T) (*fakeWings, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeWings{}
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r.Method+" "+r.URL.Path)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/msgpack")
		_, _ = w.Write([]byte{0x80})
	})}}
	srv.Start()
	t.Cleanup(srv.Close)
	host := os.Getenv(envWingsHost)
	if host == "" {
		host = "host.docker.internal"
	}
	return f, fmt.Sprintf("http://%s:%d", host, ln.Addr().(*net.TCPAddr).Port)
}

// saw checks that Wings received a request with the given method and path prefix.
func (f *fakeWings) saw(method, prefix string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, r := range f.requests {
			if strings.HasPrefix(r, method+" "+prefix) {
				return nil
			}
		}
		return fmt.Errorf("Wings got no %s %s request; got %v", method, prefix, f.requests)
	}
}

func serverConfig(name, wingsURL, ports, server string) string {
	return testNode(name, wingsURL) + fmt.Sprintf(`
resource "calagopus_node_allocations" "test" {
  node_uuid = calagopus_node.test.id
  ip        = "10.0.0.1"
  ports     = %[2]s
}

resource "calagopus_user" "owner" {
  username = replace(%[1]q, "-", "_")
  email    = "%[1]s@example.com"
}

resource "calagopus_nest" "test" {
  name   = %[1]q
  author = "tf@example.com"
}

resource "calagopus_egg" "test" {
  nest_uuid = calagopus_nest.test.id
  egg_json  = file("testdata/eggs/egg-test.json")
}

locals {
  alloc = calagopus_node_allocations.test.allocations
}

resource "calagopus_server" "test" {
  node_uuid      = calagopus_node.test.id
  owner_uuid     = calagopus_user.owner.id
  egg_uuid       = calagopus_egg.test.id
  image          = calagopus_egg.test.docker_images["Alpine"]
  skip_installer = true
%[3]s
}
`, name, ports, server)
}

func TestAccServer(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	wings, wingsURL := startFakeWings(t)
	var id string
	const ports = "[25565, 25566, 25567]"
	created := `
  name    = "Server One"
  startup = "echo started"
  limits  = { cpu = 100, memory = 1024, disk = 2048 }
  allocation_uuid             = local.alloc["25565"]
  additional_allocation_uuids = [local.alloc["25566"]]
  variables = { MESSAGE = "hi" }
`
	changed := `
  name        = "Server Two"
  description = "changed"
  startup     = "echo changed"
  limits      = { cpu = 200, memory = 2048, disk = 4096, swap = -1, io_weight = 500 }
  feature_limits = { backups = 2 }
  allocation_uuid             = local.alloc["25567"]
  additional_allocation_uuids = [local.alloc["25565"]]
  variables           = { MESSAGE = "bye" }
  labels              = { team = "lab" }
  pinned_cpus         = [0, 1]
  auto_start_behavior = "never"
  auto_kill           = { enabled = true, seconds = 30 }
  trash               = { retention = 3600, usage_threshold = 80 }
  suspended           = true
`
	noVariables := strings.Replace(changed, `variables           = { MESSAGE = "bye" }`, "", 1)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: serverConfig(name, wingsURL, ports, created),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(serverAddr, &id),
					resource.TestMatchResourceAttr(serverAddr, "id", uuidRegexp),
					resource.TestCheckResourceAttrSet(serverAddr, "uuid_short"),
					resource.TestCheckResourceAttrPair(serverAddr, "allocation_uuid", "calagopus_node_allocations.test", "allocations.25565"),
					resource.TestCheckTypeSetElemAttrPair(serverAddr, "additional_allocation_uuids.*", "calagopus_node_allocations.test", "allocations.25566"),
					resource.TestCheckResourceAttr(serverAddr, "variables.MESSAGE", "hi"),
					resource.TestCheckResourceAttr(serverAddr, "feature_limits.backups", "5"),
					resource.TestCheckResourceAttr(serverAddr, "limits.swap", "0"),
					resource.TestCheckResourceAttr(serverAddr, "deletion_protection", "true"),
					resource.TestCheckResourceAttr(serverAddr, "suspended", "false"),
					resource.TestCheckResourceAttr(serverAddr, "auto_start_behavior", "unless_stopped"),
					resource.TestCheckResourceAttr(serverAddr, "auto_kill.seconds", "30"),
					resource.TestCheckNoResourceAttr(serverAddr, "labels.%"),
					resource.TestCheckNoResourceAttr(serverAddr, "pinned_cpus.#"),
					wings.saw("POST", "/api/servers"),
				),
			},
			{
				// An allocation the server uses cannot be removed from the node.
				Config:      serverConfig(name, wingsURL, "[25565, 25567]", created),
				ExpectError: wrappedText("assigned to servers"),
			},
			{
				Config: serverConfig(name, wingsURL, ports, changed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(serverAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(serverAddr, &id),
					resource.TestCheckResourceAttr(serverAddr, "name", "Server Two"),
					resource.TestCheckResourceAttr(serverAddr, "description", "changed"),
					resource.TestCheckResourceAttr(serverAddr, "limits.memory", "2048"),
					resource.TestCheckResourceAttr(serverAddr, "limits.swap", "-1"),
					resource.TestCheckResourceAttr(serverAddr, "limits.io_weight", "500"),
					resource.TestCheckResourceAttr(serverAddr, "feature_limits.backups", "2"),
					resource.TestCheckResourceAttr(serverAddr, "feature_limits.schedules", "5"),
					resource.TestCheckResourceAttrPair(serverAddr, "allocation_uuid", "calagopus_node_allocations.test", "allocations.25567"),
					resource.TestCheckResourceAttr(serverAddr, "additional_allocation_uuids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(serverAddr, "additional_allocation_uuids.*", "calagopus_node_allocations.test", "allocations.25565"),
					resource.TestCheckResourceAttr(serverAddr, "variables.MESSAGE", "bye"),
					resource.TestCheckResourceAttr(serverAddr, "labels.team", "lab"),
					resource.TestCheckResourceAttr(serverAddr, "pinned_cpus.#", "2"),
					resource.TestCheckResourceAttr(serverAddr, "auto_start_behavior", "never"),
					resource.TestCheckResourceAttr(serverAddr, "auto_kill.seconds", "30"),
					resource.TestCheckResourceAttr(serverAddr, "trash.usage_threshold", "80"),
					resource.TestCheckResourceAttr(serverAddr, "suspended", "true"),
				),
			},
			{
				ResourceName:            serverAddr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"variables", "skip_installer"},
			},
			{
				// Removing the variable sets it back to the egg's default.
				Config: serverConfig(name, wingsURL, ports, noVariables),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(serverAddr, &id),
					resource.TestCheckNoResourceAttr(serverAddr, "variables.%"),
					func(*terraform.State) error {
						vars, err := accClient(t).ListServerVariables(context.Background(), id)
						if err != nil {
							return err
						}
						for _, v := range vars {
							if v.EnvVariable == "MESSAGE" && v.Value != "hello" {
								return fmt.Errorf("MESSAGE is %q, want the default hello", v.Value)
							}
						}
						return nil
					},
				),
			},
			{
				// Write-only values reach the panel and stay out of state.
				Config: serverConfig(name, wingsURL, ports, noVariables+`
  secret_variables_wo      = { MESSAGE = "s3cret" }
  secret_variables_version = 1
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(serverAddr, "secret_variables_wo.%"),
					func(*terraform.State) error {
						vars, err := accClient(t).ListServerVariables(context.Background(), id)
						if err != nil {
							return err
						}
						for _, v := range vars {
							if v.EnvVariable == "MESSAGE" && v.Value != "s3cret" {
								return fmt.Errorf("MESSAGE is %q, want s3cret", v.Value)
							}
						}
						return nil
					},
				),
			},
			{
				Config:      serverConfig(name, wingsURL, ports, noVariables),
				Destroy:     true,
				ExpectError: wrappedText("Server is protected from deletion"),
			},
			{
				Config: serverConfig(name, wingsURL, ports, noVariables+"  deletion_protection = false\n"),
				Check:  resource.TestCheckResourceAttr(serverAddr, "deletion_protection", "false"),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			return wings.saw("DELETE", "/api/servers/"+id)(nil)
		},
	})
}
