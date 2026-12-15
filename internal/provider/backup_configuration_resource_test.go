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

const backupAddr = "calagopus_backup_configuration.test"

func backupConfig(name, body string) string {
	return fmt.Sprintf(`
resource "calagopus_backup_configuration" "test" {
  name = %q
%s
}
`, name, body)
}

func TestAccBackupConfiguration(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	var id string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: backupConfig(name, `  backup_disk = "local"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(backupAddr, &id),
					resource.TestMatchResourceAttr(backupAddr, "id", uuidRegexp),
					resource.TestCheckResourceAttr(backupAddr, "backup_disk", "local"),
					resource.TestCheckResourceAttr(backupAddr, "shared", "false"),
					resource.TestCheckResourceAttr(backupAddr, "maintenance_enabled", "false"),
					resource.TestCheckNoResourceAttr(backupAddr, "s3.%"),
				),
			},
			{
				Config:      backupConfig(name, `  backup_disk = "kopia"`),
				ExpectError: wrappedText("needs the kopia block"),
			},
			{
				// Switch to S3 and add restic settings next to it.
				Config: backupConfig(name, `
  description = "off-site"
  shared      = true
  backup_disk = "s3"
  s3 = {
    access_key    = "AKIA0000"
    secret_key_wo = "s3-secret"
    bucket        = "backups"
    region        = "auto"
    endpoint      = "https://s3.example.com"
  }
  restic = {
    repository     = "s3:https://s3.example.com/restic"
    environment_wo = { RESTIC_PASSWORD = "restic-secret" }
    prune_jobs = [{
      cron  = "0 0 3 * * *"
      nodes = []
    }]
  }
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(backupAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(backupAddr, &id),
					resource.TestCheckResourceAttr(backupAddr, "backup_disk", "s3"),
					resource.TestCheckResourceAttr(backupAddr, "description", "off-site"),
					resource.TestCheckResourceAttr(backupAddr, "shared", "true"),
					resource.TestCheckResourceAttr(backupAddr, "s3.bucket", "backups"),
					resource.TestCheckResourceAttr(backupAddr, "s3.path_style", "true"),
					resource.TestCheckResourceAttr(backupAddr, "s3.compression_type", "zstd"),
					resource.TestCheckResourceAttr(backupAddr, "s3.part_size", "1073741824"),
					resource.TestCheckNoResourceAttr(backupAddr, "s3.secret_key_wo"),
					resource.TestCheckResourceAttr(backupAddr, "restic.retry_lock_seconds", "0"),
					resource.TestCheckResourceAttr(backupAddr, "restic.prune_jobs.0.cron", "0 0 3 * * *"),
					resource.TestCheckNoResourceAttr(backupAddr, "restic.environment_wo.%"),
					// The panel received the write-only secrets.
					func(*terraform.State) error {
						b, err := accClient(t).GetBackupConfiguration(context.Background(), id)
						if err != nil {
							return err
						}
						if b.BackupConfigs.S3.SecretKey != "s3-secret" ||
							b.BackupConfigs.Restic.Environment["RESTIC_PASSWORD"] != "restic-secret" {
							return fmt.Errorf("secrets in the panel: %+v %+v", b.BackupConfigs.S3, b.BackupConfigs.Restic)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      backupAddr,
				ImportState:       true,
				ImportStateId:     name,
				ImportStateVerify: true,
			},
			{
				// Proxmox Backup Server and Kopia, and the S3 and restic settings are removed.
				Config: backupConfig(name, `
  backup_disk = "proxmox-backup-server"
  pbs = {
    url             = "https://pbs.example.com:8007"
    datastore       = "games"
    token_id        = "backup@pbs!terraform"
    token_secret_wo = "pbs-secret"
    fingerprint     = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  }
  kopia = {
    url         = "https://kopia.example.com"
    username    = "wings@srv02"
    password_wo = "kopia-secret"
    tags        = { env = "lab" }
  }
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID(backupAddr, &id),
					resource.TestCheckNoResourceAttr(backupAddr, "description"),
					resource.TestCheckNoResourceAttr(backupAddr, "s3.%"),
					resource.TestCheckNoResourceAttr(backupAddr, "restic.%"),
					resource.TestCheckResourceAttr(backupAddr, "pbs.datastore", "games"),
					resource.TestCheckNoResourceAttr(backupAddr, "pbs.namespace"),
					resource.TestCheckResourceAttr(backupAddr, "kopia.tags.env", "lab"),
				),
			},
			{
				// A node and a location can use it.
				Config: backupConfig(name, `
  backup_disk = "local"
`) + fmt.Sprintf(`
resource "calagopus_location" "test" {
  name                      = %[1]q
  backup_configuration_uuid = calagopus_backup_configuration.test.id
}

resource "calagopus_node" "test" {
  name                      = %[1]q
  location_uuid             = calagopus_location.test.id
  backup_configuration_uuid = calagopus_backup_configuration.test.id
  url                       = "http://127.0.0.1:1"
  memory                    = 1024
  disk                      = 1024
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("calagopus_node.test", "backup_configuration_uuid", backupAddr, "id"),
					resource.TestCheckResourceAttrPair("calagopus_location.test", "backup_configuration_uuid", backupAddr, "id"),
					resource.TestCheckNoResourceAttr(backupAddr, "pbs.%"),
				),
			},
		},
	})
}
