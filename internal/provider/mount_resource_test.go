package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

const (
	mountAddr       = "calagopus_mount.test"
	eggMountAddr    = "calagopus_egg_mount.test"
	nodeMountAddr   = "calagopus_node_mount.test"
	serverMountAddr = "calagopus_server_mount.test"
)

func mountConfig(name, body string) string {
	return fmt.Sprintf(`
resource "calagopus_mount" "test" {
  name = %[1]q
%[2]s
}
`, name, body)
}

func TestAccMount(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	var id string
	paths := fmt.Sprintf(`
  source = "/srv/%[1]s"
  target = "/mnt/%[1]s"
`, name)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      mountConfig(name, paths+`  description = ""`),
				ExpectError: wrappedText("string length must be between 1 and 1024"),
			},
			{
				Config: mountConfig(name, paths) + `
data "calagopus_mount" "test" {
  name = calagopus_mount.test.name
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(mountAddr, &id),
					resource.TestMatchResourceAttr(mountAddr, "id", uuidRegexp),
					resource.TestCheckResourceAttr(mountAddr, "source", "/srv/"+name),
					resource.TestCheckResourceAttr(mountAddr, "read_only", "false"),
					resource.TestCheckResourceAttr(mountAddr, "user_mountable", "false"),
					resource.TestCheckNoResourceAttr(mountAddr, "description"),
					resource.TestCheckResourceAttrSet(mountAddr, "created"),
					resource.TestCheckResourceAttrPair("data.calagopus_mount.test", "id", mountAddr, "id"),
					resource.TestCheckResourceAttrPair("data.calagopus_mount.test", "target", mountAddr, "target"),
				),
			},
			{
				Config: mountConfig(name, fmt.Sprintf(`
  description    = "shared files"
  source         = "/srv/%[1]s-2"
  target         = "/mnt/%[1]s-2"
  read_only      = true
  user_mountable = true
`, name)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(mountAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(mountAddr, &id),
					resource.TestCheckResourceAttr(mountAddr, "description", "shared files"),
					resource.TestCheckResourceAttr(mountAddr, "source", "/srv/"+name+"-2"),
					resource.TestCheckResourceAttr(mountAddr, "target", "/mnt/"+name+"-2"),
					resource.TestCheckResourceAttr(mountAddr, "read_only", "true"),
					resource.TestCheckResourceAttr(mountAddr, "user_mountable", "true"),
				),
			},
			{
				ResourceName:      mountAddr,
				ImportState:       true,
				ImportStateId:     name,
				ImportStateVerify: true,
			},
			{
				ResourceName:      mountAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Removing the description clears it; the booleans go back to their defaults.
				Config: mountConfig(name, paths),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(mountAddr, &id),
					resource.TestCheckNoResourceAttr(mountAddr, "description"),
					resource.TestCheckResourceAttr(mountAddr, "read_only", "false"),
					resource.TestCheckResourceAttr(mountAddr, "user_mountable", "false"),
					func(*terraform.State) error {
						m, err := accClient(t).GetMount(context.Background(), id)
						if err != nil {
							return err
						}
						if m.Description != nil || m.ReadOnly || m.UserMountable {
							return fmt.Errorf("panel kept old values: %+v", m)
						}
						return nil
					},
				),
			},
			{
				// The same name is refused.
				Config: mountConfig(name, paths) + fmt.Sprintf(`
resource "calagopus_mount" "dup_name" {
  name   = %[1]q
  source = "/srv/%[1]s-other"
  target = "/mnt/%[1]s-other"
}
`, name),
				ExpectError: wrappedText("Mount already exists"),
			},
			{
				// So is the same pair of source and target under another name.
				Config: mountConfig(name, paths) + fmt.Sprintf(`
resource "calagopus_mount" "dup_paths" {
  name   = "%[1]s-other"
  source = "/srv/%[1]s"
  target = "/mnt/%[1]s"
}
`, name),
				ExpectError: wrappedText("Mount already exists"),
			},
			{
				Config: mountConfig(name, paths),
				Check:  sameID(mountAddr, &id),
			},
		},
	})
}

// mountLinksConfig is a server with a mount. links holds the link resources.
func mountLinksConfig(name, wingsURL, links string) string {
	return serverConfig(name, wingsURL, "[25565]", `
  name                = "Mount Test"
  startup             = "echo started"
  limits              = { cpu = 100, memory = 1024, disk = 2048 }
  allocation_uuid     = local.alloc["25565"]
  deletion_protection = false
`) + mountConfig(name, fmt.Sprintf(`
  source = "/srv/%[1]s"
  target = "/mnt/%[1]s"
`, name)) + links
}

// movedEgg puts the test egg in a second nest.
func movedEgg(name, config string) string {
	return strings.Replace(config, "nest_uuid = calagopus_nest.test.id", "nest_uuid = calagopus_nest.other.id", 1) + fmt.Sprintf(`
resource "calagopus_nest" "other" {
  name   = "%s-other"
  author = "tf@example.com"
}
`, name)
}

const eggMountLink = `
resource "calagopus_egg_mount" "test" {
  nest_uuid  = calagopus_egg.test.nest_uuid
  egg_uuid   = calagopus_egg.test.id
  mount_uuid = calagopus_mount.test.id
}
`

const nodeMountLink = `
resource "calagopus_node_mount" "test" {
  node_uuid  = calagopus_node.test.id
  mount_uuid = calagopus_mount.test.id
}
`

const serverMountLink = `
resource "calagopus_server_mount" "test" {
  server_uuid = calagopus_server.test.id
  mount_uuid  = calagopus_mount.test.id
  depends_on  = [calagopus_egg_mount.test, calagopus_node_mount.test]
}
`

// serverMountNoDeps has no depends_on, so it is applied without the links.
const serverMountNoDeps = `
resource "calagopus_server_mount" "test" {
  server_uuid = calagopus_server.test.id
  mount_uuid  = calagopus_mount.test.id
}
`

func TestAccMountLinks(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	_, wingsURL := startFakeWings(t)
	var mountID, serverID string
	all := eggMountLink + nodeMountLink + serverMountLink
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: mountLinksConfig(name, wingsURL, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(mountAddr, &mountID),
					sameID(serverAddr, &serverID),
				),
			},
			{
				// The panel refuses a server mount until the node and egg allow the mount.
				Config:      mountLinksConfig(name, wingsURL, eggMountLink+serverMountNoDeps),
				ExpectError: wrappedText("Mount not available to the server"),
			},
			{
				Config: mountLinksConfig(name, wingsURL, all),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(eggMountAddr, "nest_uuid", "calagopus_nest.test", "id"),
					resource.TestCheckResourceAttrPair(nodeMountAddr, "node_uuid", "calagopus_node.test", "id"),
					resource.TestCheckResourceAttrPair(serverMountAddr, "server_uuid", serverAddr, "id"),
					resource.TestCheckResourceAttrPair(serverMountAddr, "mount_uuid", mountAddr, "id"),
					func(s *terraform.State) error {
						want := s.RootModule().Resources["calagopus_egg.test"].Primary.ID + "/" + mountID
						if got := s.RootModule().Resources[eggMountAddr].Primary.ID; got != want {
							return fmt.Errorf("egg mount id is %s, want %s", got, want)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      eggMountAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      nodeMountAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      serverMountAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Moving the egg to another nest keeps the link; nest_uuid follows the egg.
				// The egg stays there: moving it back would race the second nest's deletion.
				Config: movedEgg(name, mountLinksConfig(name, wingsURL, all)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(eggMountAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(eggMountAddr, "nest_uuid", "calagopus_nest.other", "id"),
					func(s *terraform.State) error {
						nest, err := accClient(t).MountEggNest(context.Background(), mountID,
							s.RootModule().Resources["calagopus_egg.test"].Primary.ID)
						if err != nil {
							return err
						}
						if nest != s.RootModule().Resources["calagopus_nest.other"].Primary.ID {
							return fmt.Errorf("egg link is under nest %q after the move", nest)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      eggMountAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// A second link of the same pair is refused with an import hint.
				Config: movedEgg(name, mountLinksConfig(name, wingsURL, all+`
resource "calagopus_node_mount" "dup" {
  node_uuid  = calagopus_node.test.id
  mount_uuid = calagopus_mount.test.id
  depends_on = [calagopus_node_mount.test]
}
`)),
				ExpectError: wrappedText("Mount already linked"),
			},
			{
				// Removing the links unlinks them in the panel.
				Config: movedEgg(name, mountLinksConfig(name, wingsURL, "")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(serverMountAddr, plancheck.ResourceActionDestroy),
						plancheck.ExpectResourceAction(nodeMountAddr, plancheck.ResourceActionDestroy),
						plancheck.ExpectResourceAction(eggMountAddr, plancheck.ResourceActionDestroy),
					},
				},
				Check: func(s *terraform.State) error {
					c := accClient(t)
					ctx := context.Background()
					nodeID := s.RootModule().Resources["calagopus_node.test"].Primary.ID
					eggID := s.RootModule().Resources["calagopus_egg.test"].Primary.ID
					for parent, uuid := range map[client.MountParent]string{client.ServerMounts: serverID, client.NodeMounts: nodeID} {
						linked, err := c.MountLinked(ctx, parent, uuid, mountID)
						if err != nil {
							return err
						}
						if linked {
							return fmt.Errorf("mount still linked to %s %s", parent, uuid)
						}
					}
					nest, err := c.MountEggNest(ctx, mountID, eggID)
					if err != nil {
						return err
					}
					if nest != "" {
						return fmt.Errorf("mount still linked to egg %s", eggID)
					}
					return nil
				},
			},
			{
				// Deleting a mount that servers use is not refused: the panel drops its links.
				Config: movedEgg(name, mountLinksConfig(name, wingsURL, all)),
				Check: func(*terraform.State) error {
					c := accClient(t)
					if err := c.DeleteMount(context.Background(), mountID); err != nil {
						return fmt.Errorf("panel refused to delete a mount in use: %w", err)
					}
					linked, err := c.MountLinked(context.Background(), client.ServerMounts, serverID, mountID)
					if err != nil {
						return err
					}
					if linked {
						return fmt.Errorf("server still lists the deleted mount")
					}
					return nil
				},
				// The mount and its links are gone, so the next plan recreates them.
				ExpectNonEmptyPlan: true,
			},
		},
	})
}
