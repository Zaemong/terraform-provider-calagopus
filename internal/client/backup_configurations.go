package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// BackupConfigurationFull is AdminApiBackupConfiguration. The panel returns the
// secrets in backup_configs in plain text.
type BackupConfigurationFull struct {
	UUID               string        `json:"uuid"`
	Name               string        `json:"name"`
	Description        *string       `json:"description"`
	MaintenanceEnabled bool          `json:"maintenance_enabled"`
	Shared             bool          `json:"shared"`
	BackupDisk         string        `json:"backup_disk"`
	BackupConfigs      BackupConfigs `json:"backup_configs"`
	Created            time.Time     `json:"created"`
}

// BackupConfigs holds the settings of each backup driver. The panel replaces all
// of them on every update.
type BackupConfigs struct {
	S3     *BackupS3     `json:"s3"`
	Restic *BackupRestic `json:"restic"`
	PBS    *BackupPBS    `json:"pbs"`
	Kopia  *BackupKopia  `json:"kopia"`
}

type BackupS3 struct {
	AccessKey       string `json:"access_key"`
	SecretKey       string `json:"secret_key"`
	Bucket          string `json:"bucket"`
	Region          string `json:"region"`
	Endpoint        string `json:"endpoint"`
	PathStyle       bool   `json:"path_style"`
	CompressionType string `json:"compression_type"`
	PartSize        int64  `json:"part_size"`
}

type BackupRestic struct {
	Repository       string              `json:"repository"`
	RetryLockSeconds int64               `json:"retry_lock_seconds"`
	Environment      map[string]string   `json:"environment"`
	PruneJobs        []BackupResticPrune `json:"prune_jobs"`
}

type BackupResticPrune struct {
	Cron  string   `json:"cron"`
	Nodes []string `json:"nodes"`
}

type BackupPBS struct {
	URL            string  `json:"url"`
	Datastore      string  `json:"datastore"`
	Namespace      *string `json:"namespace"`
	TokenID        string  `json:"token_id"`
	TokenSecret    string  `json:"token_secret"`
	Fingerprint    *string `json:"fingerprint"`
	BackupIDPrefix *string `json:"backup_id_prefix"`
}

type BackupKopia struct {
	URL         string            `json:"url"`
	Username    string            `json:"username"`
	Password    string            `json:"password"`
	Fingerprint *string           `json:"fingerprint"`
	Tags        map[string]string `json:"tags"`
}

// BackupConfigurationRequest is the body of POST and PATCH
// /api/admin/backup-configurations. The provider always sends every field.
type BackupConfigurationRequest struct {
	Name               string        `json:"name"`
	Description        *string       `json:"description"`
	MaintenanceEnabled bool          `json:"maintenance_enabled"`
	Shared             bool          `json:"shared"`
	BackupDisk         string        `json:"backup_disk"`
	BackupConfigs      BackupConfigs `json:"backup_configs"`
}

const backupConfigurationsPath = "/api/admin/backup-configurations"

func backupConfigurationPath(uuid string) string {
	return backupConfigurationsPath + "/" + url.PathEscape(uuid)
}

func (c *Client) CreateBackupConfiguration(ctx context.Context, req BackupConfigurationRequest) (*BackupConfigurationFull, error) {
	var out BackupConfigurationFull
	if err := c.createResource(ctx, backupConfigurationsPath, "backup_configuration", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetBackupConfiguration(ctx context.Context, uuid string) (*BackupConfigurationFull, error) {
	var out BackupConfigurationFull
	if err := c.getResource(ctx, backupConfigurationPath(uuid), "backup_configuration", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateBackupConfiguration sends every field. PATCH treats a null description
// as "clear it".
func (c *Client) UpdateBackupConfiguration(ctx context.Context, uuid string, req BackupConfigurationRequest) error {
	return c.do(ctx, http.MethodPatch, backupConfigurationPath(uuid), nil, req, nil)
}

func (c *Client) DeleteBackupConfiguration(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, backupConfigurationPath(uuid), nil, nil, nil)
}

func (c *Client) ListBackupConfigurations(ctx context.Context, page, perPage int, search string) (*Page[BackupConfigurationFull], error) {
	return listResource[BackupConfigurationFull](ctx, c, backupConfigurationsPath, "backup_configurations", page, perPage, search)
}

func (c *Client) FindBackupConfigurationByName(ctx context.Context, name string) (*BackupConfigurationFull, error) {
	return findByName(ctx, name, c.ListBackupConfigurations, func(b BackupConfigurationFull) string { return b.Name })
}
