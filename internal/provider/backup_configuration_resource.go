package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                   = (*backupConfigurationResource)(nil)
	_ resource.ResourceWithConfigure      = (*backupConfigurationResource)(nil)
	_ resource.ResourceWithImportState    = (*backupConfigurationResource)(nil)
	_ resource.ResourceWithValidateConfig = (*backupConfigurationResource)(nil)
)

var backupDisks = []string{"local", "s3", "ddup-bak", "btrfs", "zfs", "restic", "proxmox-backup-server", "kopia"}

// Defaults of the panel's backup configuration form
// (frontend/src/pages/admin/backup-configurations/backupConfigurationFormValues.tsx).
const (
	defaultS3Compression = "zstd"
	defaultS3PartSize    = 1024 * 1024 * 1024
	defaultS3PathStyle   = true
)

var sha256FingerprintRegexp = regexp.MustCompile(`^[0-9a-f]{64}$`)

func newBackupConfigurationResource() resource.Resource {
	return &backupConfigurationResource{}
}

type backupConfigurationResource struct {
	client *client.Client
}

type backupConfigurationModel struct {
	ID                 types.String       `tfsdk:"id"`
	Name               types.String       `tfsdk:"name"`
	Description        types.String       `tfsdk:"description"`
	MaintenanceEnabled types.Bool         `tfsdk:"maintenance_enabled"`
	Shared             types.Bool         `tfsdk:"shared"`
	BackupDisk         types.String       `tfsdk:"backup_disk"`
	S3                 *backupS3Model     `tfsdk:"s3"`
	Restic             *backupResticModel `tfsdk:"restic"`
	PBS                *backupPBSModel    `tfsdk:"pbs"`
	Kopia              *backupKopiaModel  `tfsdk:"kopia"`
	SecretVersion      types.Int64        `tfsdk:"secret_version"`
	Created            types.String       `tfsdk:"created"`
}

type backupS3Model struct {
	AccessKey       types.String `tfsdk:"access_key"`
	SecretKeyWO     types.String `tfsdk:"secret_key_wo"`
	Bucket          types.String `tfsdk:"bucket"`
	Region          types.String `tfsdk:"region"`
	Endpoint        types.String `tfsdk:"endpoint"`
	PathStyle       types.Bool   `tfsdk:"path_style"`
	CompressionType types.String `tfsdk:"compression_type"`
	PartSize        types.Int64  `tfsdk:"part_size"`
}

type backupResticModel struct {
	Repository       types.String           `tfsdk:"repository"`
	RetryLockSeconds types.Int64            `tfsdk:"retry_lock_seconds"`
	EnvironmentWO    types.Map              `tfsdk:"environment_wo"`
	PruneJobs        []backupResticPruneJob `tfsdk:"prune_jobs"`
}

type backupResticPruneJob struct {
	Cron  types.String `tfsdk:"cron"`
	Nodes types.List   `tfsdk:"nodes"`
}

type backupPBSModel struct {
	URL            types.String `tfsdk:"url"`
	Datastore      types.String `tfsdk:"datastore"`
	Namespace      types.String `tfsdk:"namespace"`
	TokenID        types.String `tfsdk:"token_id"`
	TokenSecretWO  types.String `tfsdk:"token_secret_wo"`
	Fingerprint    types.String `tfsdk:"fingerprint"`
	BackupIDPrefix types.String `tfsdk:"backup_id_prefix"`
}

type backupKopiaModel struct {
	URL         types.String `tfsdk:"url"`
	Username    types.String `tfsdk:"username"`
	PasswordWO  types.String `tfsdk:"password_wo"`
	Fingerprint types.String `tfsdk:"fingerprint"`
	Tags        types.Map    `tfsdk:"tags"`
}

func (r *backupConfigurationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_backup_configuration"
}

func secretAttr(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: desc + " Write-only: sent on every apply that changes the configuration, never kept in state.",
		Required:    true,
		Sensitive:   true,
		WriteOnly:   true,
		Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
	}
}

func reqStr(desc string, minLen int) schema.StringAttribute {
	return schema.StringAttribute{
		Description: desc, Required: true,
		Validators: []validator.String{stringvalidator.LengthBetween(minLen, 255)},
	}
}

func optStr(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: desc, Optional: true,
		Validators: []validator.String{stringvalidator.LengthBetween(1, 255)},
	}
}

func fingerprintAttr() schema.StringAttribute {
	return schema.StringAttribute{
		Description: "SHA-256 fingerprint of the server's TLS certificate, as 64 lowercase hex digits without colons.",
		Optional:    true,
		Validators: []validator.String{stringvalidator.RegexMatches(sha256FingerprintRegexp,
			"must be 64 lowercase hex digits without colons")},
	}
}

func (r *backupConfigurationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A backup configuration says where the backups of servers go. Set backup_disk, and the " +
			"block for its driver for s3, restic, proxmox-backup-server and kopia. The secrets are write-only, " +
			"and the panel replaces the driver settings on every update, so every apply that changes the " +
			"configuration sends them again. Names are unique.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the backup configuration, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				Description: "Description.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"maintenance_enabled": schema.BoolAttribute{
				Description: "Whether backups with this configuration are paused. Default: false.",
				Optional:    true, Computed: true, Default: booldefault.StaticBool(false),
			},
			"shared": schema.BoolAttribute{
				Description: "Whether servers of other nodes and locations may use this configuration. Default: false.",
				Optional:    true, Computed: true, Default: booldefault.StaticBool(false),
			},
			"backup_disk": schema.StringAttribute{
				Description: "Where backups go: local (the Wings host), s3, ddup-bak, btrfs, zfs, restic, " +
					"proxmox-backup-server or kopia.",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf(backupDisks...)},
			},
			"s3": schema.SingleNestedAttribute{
				Description: "S3 settings, for backup_disk = \"s3\".",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"access_key":    reqStr("Access key.", 1),
					"secret_key_wo": secretAttr("Secret key."),
					"bucket":        reqStr("Bucket.", 1),
					"region":        reqStr("Region.", 1),
					"endpoint":      reqStr("Endpoint URL, such as https://s3.example.com.", 1),
					"path_style": schema.BoolAttribute{
						Description: "Whether to use path-style URLs. Default: true.",
						Optional:    true, Computed: true, Default: booldefault.StaticBool(defaultS3PathStyle),
					},
					"compression_type": schema.StringAttribute{
						Description: "Compression: none, gz, xz, lzip, bz2, lz4 or zstd. Default: zstd.",
						Optional:    true, Computed: true, Default: stringdefault.StaticString(defaultS3Compression),
						Validators: []validator.String{stringvalidator.OneOf("none", "gz", "xz", "lzip", "bz2", "lz4", "zstd")},
					},
					"part_size": schema.Int64Attribute{
						Description: "Size of each part of a multipart upload, in bytes. Default: 1 GiB.",
						Optional:    true, Computed: true, Default: int64default.StaticInt64(defaultS3PartSize),
						Validators: []validator.Int64{int64validator.AtLeast(0)},
					},
				},
			},
			"restic": schema.SingleNestedAttribute{
				Description: "restic settings, for backup_disk = \"restic\".",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"repository": reqStr("Repository, such as s3:https://s3.example.com/bucket.", 3),
					"retry_lock_seconds": schema.Int64Attribute{
						Description: "How long restic waits for a locked repository, in seconds. Default: 0.",
						Optional:    true, Computed: true, Default: int64default.StaticInt64(0),
						Validators: []validator.Int64{int64validator.AtLeast(0)},
					},
					"environment_wo": schema.MapAttribute{
						Description: "Environment variables for restic, such as RESTIC_PASSWORD. The panel treats " +
							"every value as a secret, so the map is write-only.",
						Required:    true,
						Sensitive:   true,
						WriteOnly:   true,
						ElementType: types.StringType,
					},
					"prune_jobs": schema.ListNestedAttribute{
						Description: "When to prune the repository, and from which nodes.",
						Optional:    true,
						Validators:  []validator.List{listvalidator.SizeAtMost(50)},
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"cron": schema.StringAttribute{
								Description: "Cron expression with seconds, such as \"0 0 3 * * *\".",
								Required:    true,
							},
							"nodes": schema.ListAttribute{
								Description: "UUIDs of the nodes that run the prune.",
								Required:    true,
								ElementType: types.StringType,
								Validators:  []validator.List{listvalidator.ValueStringsAre(uuidValidator())},
							},
						}},
					},
				},
			},
			"pbs": schema.SingleNestedAttribute{
				Description: "Proxmox Backup Server settings, for backup_disk = \"proxmox-backup-server\".",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"url":       reqStr("URL of the server.", 1),
					"datastore": reqStr("Datastore.", 1),
					"namespace": optStr("Namespace."),
					"token_id": schema.StringAttribute{
						Description: "API token ID, as user@realm!token-name.",
						Required:    true,
						Validators: []validator.String{stringvalidator.RegexMatches(
							regexp.MustCompile(`^[^\s:/!@]+@[A-Za-z][A-Za-z0-9._-]*![A-Za-z0-9._-]+$`),
							"must look like user@realm!token-name")},
					},
					"token_secret_wo":  secretAttr("API token secret."),
					"fingerprint":      fingerprintAttr(),
					"backup_id_prefix": optStr("Prefix of backup IDs."),
				},
			},
			"kopia": schema.SingleNestedAttribute{
				Description: "Kopia settings, for backup_disk = \"kopia\".",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"url":         reqStr("URL of the Kopia server.", 1),
					"username":    reqStr("Username, as user@host.", 1),
					"password_wo": secretAttr("Password."),
					"fingerprint": fingerprintAttr(),
					"tags": schema.MapAttribute{
						Description: "Tags added to snapshots.",
						Optional:    true,
						ElementType: types.StringType,
					},
				},
			},
			"secret_version": schema.Int64Attribute{
				Description: "Change this number to send the write-only secrets again when nothing else " +
					"changed. Terraform cannot see changes to write-only values.",
				Optional: true,
			},
			"created": schema.StringAttribute{
				Description:   "Time the backup configuration was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// ValidateConfig requires the driver block for backup_disk.
func (r *backupConfigurationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg backupConfigurationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.BackupDisk.IsUnknown() {
		return
	}
	need := map[string]struct {
		attr string
		set  bool
	}{
		"s3":                    {"s3", cfg.S3 != nil},
		"restic":                {"restic", cfg.Restic != nil},
		"proxmox-backup-server": {"pbs", cfg.PBS != nil},
		"kopia":                 {"kopia", cfg.Kopia != nil},
	}
	if n, ok := need[cfg.BackupDisk.ValueString()]; ok && !n.set {
		resp.Diagnostics.AddAttributeError(path.Root(n.attr), "Missing driver settings",
			fmt.Sprintf("backup_disk = %q needs the %s block.", cfg.BackupDisk.ValueString(), n.attr))
	}
}

func (r *backupConfigurationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

// request builds the request from the plan, with the write-only secrets taken
// from the configuration.
func backupRequest(ctx context.Context, plan, cfg *backupConfigurationModel) (client.BackupConfigurationRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	req := client.BackupConfigurationRequest{
		Name:               plan.Name.ValueString(),
		Description:        stringPtr(plan.Description),
		MaintenanceEnabled: plan.MaintenanceEnabled.ValueBool(),
		Shared:             plan.Shared.ValueBool(),
		BackupDisk:         plan.BackupDisk.ValueString(),
	}
	if p := plan.S3; p != nil {
		req.BackupConfigs.S3 = &client.BackupS3{
			AccessKey:       p.AccessKey.ValueString(),
			SecretKey:       cfg.S3.SecretKeyWO.ValueString(),
			Bucket:          p.Bucket.ValueString(),
			Region:          p.Region.ValueString(),
			Endpoint:        p.Endpoint.ValueString(),
			PathStyle:       p.PathStyle.ValueBool(),
			CompressionType: p.CompressionType.ValueString(),
			PartSize:        p.PartSize.ValueInt64(),
		}
	}
	if p := plan.Restic; p != nil {
		env := map[string]string{}
		diags.Append(cfg.Restic.EnvironmentWO.ElementsAs(ctx, &env, false)...)
		jobs := []client.BackupResticPrune{}
		for _, j := range p.PruneJobs {
			nodes := []string{}
			diags.Append(j.Nodes.ElementsAs(ctx, &nodes, false)...)
			jobs = append(jobs, client.BackupResticPrune{Cron: j.Cron.ValueString(), Nodes: nodes})
		}
		req.BackupConfigs.Restic = &client.BackupRestic{
			Repository:       p.Repository.ValueString(),
			RetryLockSeconds: p.RetryLockSeconds.ValueInt64(),
			Environment:      env,
			PruneJobs:        jobs,
		}
	}
	if p := plan.PBS; p != nil {
		req.BackupConfigs.PBS = &client.BackupPBS{
			URL:            p.URL.ValueString(),
			Datastore:      p.Datastore.ValueString(),
			Namespace:      stringPtr(p.Namespace),
			TokenID:        p.TokenID.ValueString(),
			TokenSecret:    cfg.PBS.TokenSecretWO.ValueString(),
			Fingerprint:    stringPtr(p.Fingerprint),
			BackupIDPrefix: stringPtr(p.BackupIDPrefix),
		}
	}
	if p := plan.Kopia; p != nil {
		tags := map[string]string{}
		if !p.Tags.IsNull() {
			diags.Append(p.Tags.ElementsAs(ctx, &tags, false)...)
		}
		req.BackupConfigs.Kopia = &client.BackupKopia{
			URL:         p.URL.ValueString(),
			Username:    p.Username.ValueString(),
			Password:    cfg.Kopia.PasswordWO.ValueString(),
			Fingerprint: stringPtr(p.Fingerprint),
			Tags:        tags,
		}
	}
	return req, diags
}

// fromAPI copies a panel response into m. The secrets are not kept, and empty
// optional maps and lists stay null when they were not configured.
func (m *backupConfigurationModel) fromAPI(ctx context.Context, b *client.BackupConfigurationFull) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(b.UUID)
	m.Name = types.StringValue(b.Name)
	m.Description = types.StringPointerValue(b.Description)
	m.MaintenanceEnabled = types.BoolValue(b.MaintenanceEnabled)
	m.Shared = types.BoolValue(b.Shared)
	m.BackupDisk = types.StringValue(b.BackupDisk)
	m.Created = formatTime(b.Created)

	m.S3 = nil
	if s := b.BackupConfigs.S3; s != nil {
		m.S3 = &backupS3Model{
			AccessKey: types.StringValue(s.AccessKey), SecretKeyWO: types.StringNull(),
			Bucket: types.StringValue(s.Bucket), Region: types.StringValue(s.Region),
			Endpoint: types.StringValue(s.Endpoint), PathStyle: types.BoolValue(s.PathStyle),
			CompressionType: types.StringValue(s.CompressionType), PartSize: types.Int64Value(s.PartSize),
		}
	}

	var priorJobs []backupResticPruneJob
	if m.Restic != nil {
		priorJobs = m.Restic.PruneJobs
	}
	m.Restic = nil
	if s := b.BackupConfigs.Restic; s != nil {
		var jobs []backupResticPruneJob
		for _, j := range s.PruneJobs {
			nodes, d := types.ListValueFrom(ctx, types.StringType, j.Nodes)
			diags.Append(d...)
			jobs = append(jobs, backupResticPruneJob{Cron: types.StringValue(j.Cron), Nodes: nodes})
		}
		if len(jobs) == 0 && priorJobs != nil {
			jobs = []backupResticPruneJob{}
		}
		m.Restic = &backupResticModel{
			Repository:       types.StringValue(s.Repository),
			RetryLockSeconds: types.Int64Value(s.RetryLockSeconds),
			EnvironmentWO:    types.MapNull(types.StringType),
			PruneJobs:        jobs,
		}
	}

	m.PBS = nil
	if s := b.BackupConfigs.PBS; s != nil {
		m.PBS = &backupPBSModel{
			URL: types.StringValue(s.URL), Datastore: types.StringValue(s.Datastore),
			Namespace: types.StringPointerValue(s.Namespace), TokenID: types.StringValue(s.TokenID),
			TokenSecretWO: types.StringNull(), Fingerprint: types.StringPointerValue(s.Fingerprint),
			BackupIDPrefix: types.StringPointerValue(s.BackupIDPrefix),
		}
	}

	priorTags := types.MapNull(types.StringType)
	if m.Kopia != nil {
		priorTags = m.Kopia.Tags
	}
	m.Kopia = nil
	if s := b.BackupConfigs.Kopia; s != nil {
		tags := types.MapNull(types.StringType)
		if len(s.Tags) > 0 || !priorTags.IsNull() {
			var d diag.Diagnostics
			tags, d = types.MapValueFrom(ctx, types.StringType, nonNilMap(s.Tags))
			diags.Append(d...)
		}
		m.Kopia = &backupKopiaModel{
			URL: types.StringValue(s.URL), Username: types.StringValue(s.Username),
			PasswordWO: types.StringNull(), Fingerprint: types.StringPointerValue(s.Fingerprint), Tags: tags,
		}
	}
	return diags
}

func (r *backupConfigurationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg backupConfigurationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := backupRequest(ctx, &plan, &cfg)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.client.CreateBackupConfiguration(ctx, body)
	if client.IsConflict(err) {
		summary, detail := existsError("backup configuration", body.Name, err)
		resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create backup configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, b)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *backupConfigurationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state backupConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.client.GetBackupConfiguration(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read backup configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(state.fromAPI(ctx, b)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *backupConfigurationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg, state backupConfigurationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := backupRequest(ctx, &plan, &cfg)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	if err := r.client.UpdateBackupConfiguration(ctx, id, body); err != nil {
		if client.IsConflict(err) {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Backup configuration name already in use",
				fmt.Sprintf("Another backup configuration is named %q.\n\n%s", body.Name, err))
			return
		}
		resp.Diagnostics.AddError("Failed to update backup configuration", err.Error())
		return
	}
	b, err := r.client.GetBackupConfiguration(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read backup configuration after update", err.Error())
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, b)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *backupConfigurationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state backupConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteBackupConfiguration(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete backup configuration", err.Error())
	}
}

// ImportState accepts a UUID or a name. The secrets cannot be imported; write
// them in the configuration and the next apply sends them.
func (r *backupConfigurationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "backup configuration", r.client.FindBackupConfigurationByName,
		func(b *client.BackupConfigurationFull) string { return b.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
