package provider

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                   = (*serverResource)(nil)
	_ resource.ResourceWithConfigure      = (*serverResource)(nil)
	_ resource.ResourceWithImportState    = (*serverResource)(nil)
	_ resource.ResourceWithValidateConfig = (*serverResource)(nil)
)

// Defaults of the panel's server form (frontend/src/pages/admin/servers/serverFormValues.tsx).
const defaultFeatureLimit = 5

func newServerResource() resource.Resource {
	return &serverResource{}
}

type serverResource struct {
	client *client.Client
}

type serverModel struct {
	ID                          types.String `tfsdk:"id"`
	UUIDShort                   types.String `tfsdk:"uuid_short"`
	Name                        types.String `tfsdk:"name"`
	Description                 types.String `tfsdk:"description"`
	ExternalID                  types.String `tfsdk:"external_id"`
	NodeUUID                    types.String `tfsdk:"node_uuid"`
	OwnerUUID                   types.String `tfsdk:"owner_uuid"`
	EggUUID                     types.String `tfsdk:"egg_uuid"`
	BackupConfigurationUUID     types.String `tfsdk:"backup_configuration_uuid"`
	AllocationUUID              types.String `tfsdk:"allocation_uuid"`
	AdditionalAllocationUUIDs   types.Set    `tfsdk:"additional_allocation_uuids"`
	Limits                      types.Object `tfsdk:"limits"`
	FeatureLimits               types.Object `tfsdk:"feature_limits"`
	PinnedCPUs                  types.Set    `tfsdk:"pinned_cpus"`
	Startup                     types.String `tfsdk:"startup"`
	Image                       types.String `tfsdk:"image"`
	Labels                      types.Map    `tfsdk:"labels"`
	Timezone                    types.String `tfsdk:"timezone"`
	Trash                       types.Object `tfsdk:"trash"`
	AutoKill                    types.Object `tfsdk:"auto_kill"`
	AutoStartBehavior           types.String `tfsdk:"auto_start_behavior"`
	HugepagesPassthroughEnabled types.Bool   `tfsdk:"hugepages_passthrough_enabled"`
	KVMPassthroughEnabled       types.Bool   `tfsdk:"kvm_passthrough_enabled"`
	Suspended                   types.Bool   `tfsdk:"suspended"`
	Variables                   types.Map    `tfsdk:"variables"`
	SecretVariablesWO           types.Map    `tfsdk:"secret_variables_wo"`
	SecretVariablesVersion      types.Int64  `tfsdk:"secret_variables_version"`
	StartOnCompletion           types.Bool   `tfsdk:"start_on_completion"`
	SkipInstaller               types.Bool   `tfsdk:"skip_installer"`
	DeletionProtection          types.Bool   `tfsdk:"deletion_protection"`
	DeleteBackups               types.Bool   `tfsdk:"delete_backups"`
	ForceDelete                 types.Bool   `tfsdk:"force_delete"`
	Status                      types.String `tfsdk:"status"`
	Created                     types.String `tfsdk:"created"`
}

type serverLimitsModel struct {
	CPU               types.Int64 `tfsdk:"cpu"`
	Memory            types.Int64 `tfsdk:"memory"`
	MemoryOverhead    types.Int64 `tfsdk:"memory_overhead"`
	Swap              types.Int64 `tfsdk:"swap"`
	Disk              types.Int64 `tfsdk:"disk"`
	IOWeight          types.Int64 `tfsdk:"io_weight"`
	BandwidthUpload   types.Int64 `tfsdk:"bandwidth_upload"`
	BandwidthDownload types.Int64 `tfsdk:"bandwidth_download"`
}

var serverLimitsType = map[string]attr.Type{
	"cpu": types.Int64Type, "memory": types.Int64Type, "memory_overhead": types.Int64Type,
	"swap": types.Int64Type, "disk": types.Int64Type, "io_weight": types.Int64Type,
	"bandwidth_upload": types.Int64Type, "bandwidth_download": types.Int64Type,
}

type serverFeatureLimitsModel struct {
	Allocations types.Int64 `tfsdk:"allocations"`
	Databases   types.Int64 `tfsdk:"databases"`
	Backups     types.Int64 `tfsdk:"backups"`
	Schedules   types.Int64 `tfsdk:"schedules"`
}

var serverFeatureLimitsType = map[string]attr.Type{
	"allocations": types.Int64Type, "databases": types.Int64Type,
	"backups": types.Int64Type, "schedules": types.Int64Type,
}

type serverTrashModel struct {
	Retention      types.Int64 `tfsdk:"retention"`
	UsageThreshold types.Int64 `tfsdk:"usage_threshold"`
}

var serverTrashType = map[string]attr.Type{"retention": types.Int64Type, "usage_threshold": types.Int64Type}

type serverAutoKillModel struct {
	Enabled types.Bool  `tfsdk:"enabled"`
	Seconds types.Int64 `tfsdk:"seconds"`
}

var serverAutoKillType = map[string]attr.Type{"enabled": types.BoolType, "seconds": types.Int64Type}

func (r *serverResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server"
}

func int64Default(desc string, def int64, v ...validator.Int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		Description: desc, Optional: true, Computed: true,
		Default: int64default.StaticInt64(def), Validators: v,
	}
}

func boolDefault(desc string, def bool) schema.BoolAttribute {
	return schema.BoolAttribute{Description: desc, Optional: true, Computed: true, Default: booldefault.StaticBool(def)}
}

func bandwidthValidator() validator.Int64 {
	return int64validator.Any(int64validator.OneOf(0), int64validator.Between(8, 100_000_000_000))
}

func (r *serverResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	featureDefault := types.ObjectValueMust(serverFeatureLimitsType, map[string]attr.Value{
		"allocations": types.Int64Value(defaultFeatureLimit), "databases": types.Int64Value(defaultFeatureLimit),
		"backups": types.Int64Value(defaultFeatureLimit), "schedules": types.Int64Value(defaultFeatureLimit),
	})
	resp.Schema = schema.Schema{
		Description: "A game server on a node. Creating it installs the server on the node through Wings, " +
			"and destroying it deletes the server's files there. deletion_protection is on by default, so " +
			"set it to false and apply before a destroy or a replacement.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the server, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"uuid_short": schema.StringAttribute{
				Description:   "Short form of the UUID that the panel shows.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name, 3 to 255 characters.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(3, 255)},
			},
			"description": schema.StringAttribute{
				Description: "Description.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"external_id": schema.StringAttribute{
				Description: "ID of the server in another system. Must be unique.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"node_uuid": schema.StringAttribute{
				Description: "UUID of the node. Changing it replaces the server, which deletes its files; " +
					"use a transfer in the panel to move a server.",
				Required:      true,
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"owner_uuid": schema.StringAttribute{
				Description: "UUID of the user who owns the server.",
				Required:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"egg_uuid": schema.StringAttribute{
				Description: "UUID of the egg. Changing it keeps the server's files and does not reinstall it.",
				Required:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"backup_configuration_uuid": schema.StringAttribute{
				Description: "UUID of the backup configuration. Without it the server uses the one of its node or location.",
				Optional:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"allocation_uuid": schema.StringAttribute{
				Description: "UUID of the node allocation that is the server's primary IP and port, as in the " +
					"allocations map of calagopus_node_allocations.",
				Optional:   true,
				Validators: []validator.String{uuidValidator()},
			},
			"additional_allocation_uuids": schema.SetAttribute{
				Description: "UUIDs of the node allocations the server has besides the primary one.",
				Optional:    true,
				ElementType: types.StringType,
				Validators:  []validator.Set{setvalidator.ValueStringsAre(uuidValidator())},
			},
			"limits": schema.SingleNestedAttribute{
				Description: "Resource limits.",
				Required:    true,
				Attributes: map[string]schema.Attribute{
					"cpu": schema.Int64Attribute{
						Description: "CPU limit in percent of one core; 0 is no limit.",
						Required:    true, Validators: []validator.Int64{int64validator.AtLeast(0)},
					},
					"memory": schema.Int64Attribute{
						Description: "Memory limit in MiB; 0 is no limit.",
						Required:    true, Validators: []validator.Int64{int64validator.AtLeast(0)},
					},
					"memory_overhead": int64Default("Memory the container may use beyond the limit, in MiB. Default: 0.",
						0, int64validator.AtLeast(0)),
					"swap": int64Default("Swap in MiB; -1 is no limit and 0 is no swap. Default: 0.",
						0, int64validator.AtLeast(-1)),
					"disk": schema.Int64Attribute{
						Description: "Disk limit in MiB; 0 is no limit.",
						Required:    true, Validators: []validator.Int64{int64validator.AtLeast(0)},
					},
					"io_weight": schema.Int64Attribute{
						Description: "Block IO weight, 0 to 1000.",
						Optional:    true, Validators: []validator.Int64{int64validator.Between(0, 1000)},
					},
					"bandwidth_upload": int64Default("Upload limit in bits per second; 0 is no limit, otherwise at least 8. Default: 0.",
						0, bandwidthValidator()),
					"bandwidth_download": int64Default("Download limit in bits per second; 0 is no limit, otherwise at least 8. Default: 0.",
						0, bandwidthValidator()),
				},
			},
			"feature_limits": schema.SingleNestedAttribute{
				Description: "How many allocations, databases, backups and schedules the server's users may create. " +
					"Default: 5 of each.",
				Optional: true, Computed: true,
				Default: objectdefault.StaticValue(featureDefault),
				Attributes: map[string]schema.Attribute{
					"allocations": int64Default("Allocations. Default: 5.", defaultFeatureLimit, int64validator.AtLeast(0)),
					"databases":   int64Default("Databases. Default: 5.", defaultFeatureLimit, int64validator.AtLeast(0)),
					"backups":     int64Default("Backups. Default: 5.", defaultFeatureLimit, int64validator.AtLeast(0)),
					"schedules":   int64Default("Schedules. Default: 5.", defaultFeatureLimit, int64validator.AtLeast(0)),
				},
			},
			"pinned_cpus": schema.SetAttribute{
				Description: "CPU cores the server may run on. Empty or unset means any core.",
				Optional:    true,
				ElementType: types.Int64Type,
				Validators:  []validator.Set{setvalidator.ValueInt64sAre(int64validator.AtLeast(0))},
			},
			"startup": schema.StringAttribute{
				Description: "Startup command, such as one of the startup_commands of the egg.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 8192)},
			},
			"image": schema.StringAttribute{
				Description: "Docker image, such as one of the docker_images of the egg.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(2, 255)},
			},
			"labels": schema.MapAttribute{
				Description: "Docker labels of the container. Service and ContainerType are reserved by Wings.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Map{
					mapvalidator.SizeAtMost(64),
					mapvalidator.KeysAre(stringvalidator.NoneOf("Service", "ContainerType")),
				},
			},
			"timezone": schema.StringAttribute{
				Description: "IANA time zone of the container, such as Asia/Tokyo.",
				Optional:    true,
			},
			"trash": schema.SingleNestedAttribute{
				Description: "Trash policy. Unset uses the panel's defaults.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"retention": schema.Int64Attribute{
						Description: "How long deleted files stay in the trash, in seconds; 0 keeps them until the threshold.",
						Required:    true, Validators: []validator.Int64{int64validator.Between(0, 365*24*60*60)},
					},
					"usage_threshold": schema.Int64Attribute{
						Description: "Disk usage in percent of the disk limit at which the trash is emptied; 0 turns it off.",
						Required:    true, Validators: []validator.Int64{int64validator.Between(0, 100)},
					},
				},
			},
			"auto_kill": schema.SingleNestedAttribute{
				Description: "Whether Wings kills the server when it does not stop in time. Default: off, 30 seconds.",
				Optional:    true, Computed: true,
				Default: objectdefault.StaticValue(types.ObjectValueMust(serverAutoKillType, map[string]attr.Value{
					"enabled": types.BoolValue(false), "seconds": types.Int64Value(30),
				})),
				Attributes: map[string]schema.Attribute{
					"enabled": boolDefault("Whether auto kill is on. Default: false.", false),
					"seconds": int64Default("Seconds to wait, 1 to 3600. Default: 30.", 30, int64validator.Between(1, 3600)),
				},
			},
			"auto_start_behavior": schema.StringAttribute{
				Description: "When Wings starts the server after the node boots: always, unless_stopped or never. " +
					"Default: unless_stopped.",
				Optional: true, Computed: true,
				Default:    stringdefault.StaticString("unless_stopped"),
				Validators: []validator.String{stringvalidator.OneOf("always", "unless_stopped", "never")},
			},
			"hugepages_passthrough_enabled": boolDefault("Whether to pass huge pages to the container. Default: false.", false),
			"kvm_passthrough_enabled":       boolDefault("Whether to pass /dev/kvm to the container. Default: false.", false),
			"suspended":                     boolDefault("Whether the server is suspended. Default: false.", false),
			"variables": schema.MapAttribute{
				Description: "Values of egg variables by env_variable. Only the variables written here are " +
					"managed; removing one sets it back to the egg's default.",
				Optional:    true,
				ElementType: types.StringType,
			},
			"secret_variables_wo": schema.MapAttribute{
				Description: "Values of egg variables that are secrets, such as an RCON password. Write-only: " +
					"sent on create, when secret_variables_version or the egg changes, never kept in state.",
				Optional:    true,
				Sensitive:   true,
				WriteOnly:   true,
				ElementType: types.StringType,
			},
			"secret_variables_version": schema.Int64Attribute{
				Description: "Change this number to send secret_variables_wo again.",
				Optional:    true,
			},
			"start_on_completion": boolDefault("Whether to start the server after the install. Used only on create. Default: true.", true),
			"skip_installer":      boolDefault("Whether to skip the egg's install script. Used only on create. Default: false.", false),
			"deletion_protection": boolDefault("Whether destroying the server is refused. Default: true.", true),
			"delete_backups":      boolDefault("Whether destroying the server deletes its backups too. Default: false.", false),
			"force_delete": boolDefault("Whether destroying the server goes on when Wings or a database host "+
				"cannot delete its part. Default: false.", false),
			"status": schema.StringAttribute{
				Description: "Install state: installing, install_failed, restoring_backup, backup_restore_failed, " +
					"or null when the server is ready.",
				Computed: true,
			},
			"created": schema.StringAttribute{
				Description:   "Time the server was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *serverResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg serverModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !cfg.AllocationUUID.IsNull() && !cfg.AllocationUUID.IsUnknown() && !cfg.AdditionalAllocationUUIDs.IsUnknown() {
		for _, e := range cfg.AdditionalAllocationUUIDs.Elements() {
			if s, ok := e.(types.String); ok && s.Equal(cfg.AllocationUUID) {
				resp.Diagnostics.AddAttributeError(path.Root("additional_allocation_uuids"), "Primary allocation listed twice",
					"allocation_uuid is also in additional_allocation_uuids. List it only in allocation_uuid.")
			}
		}
	}
	var vars, secrets map[string]string
	if !cfg.Variables.IsNull() && !cfg.Variables.IsUnknown() {
		resp.Diagnostics.Append(cfg.Variables.ElementsAs(ctx, &vars, false)...)
	}
	if !cfg.SecretVariablesWO.IsNull() && !cfg.SecretVariablesWO.IsUnknown() {
		resp.Diagnostics.Append(cfg.SecretVariablesWO.ElementsAs(ctx, &secrets, false)...)
	}
	for k := range secrets {
		if _, ok := vars[k]; ok {
			resp.Diagnostics.AddAttributeError(path.Root("secret_variables_wo"), "Variable listed twice",
				fmt.Sprintf("%s is in both variables and secret_variables_wo.", k))
		}
	}
}

func (r *serverResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

// serverParts holds the nested objects of a model as Go values.
type serverParts struct {
	limits   serverLimitsModel
	features serverFeatureLimitsModel
	trash    *client.ServerTrash
	autoKill *client.ServerAutoKill
	pinned   []int64
	labels   map[string]string
}

func (m *serverModel) parts(ctx context.Context) (serverParts, diag.Diagnostics) {
	var p serverParts
	var diags diag.Diagnostics
	diags.Append(m.Limits.As(ctx, &p.limits, basetypes.ObjectAsOptions{})...)
	diags.Append(m.FeatureLimits.As(ctx, &p.features, basetypes.ObjectAsOptions{})...)
	if !m.Trash.IsNull() && !m.Trash.IsUnknown() {
		var t serverTrashModel
		diags.Append(m.Trash.As(ctx, &t, basetypes.ObjectAsOptions{})...)
		p.trash = &client.ServerTrash{Retention: t.Retention.ValueInt64(), UsageThreshold: t.UsageThreshold.ValueInt64()}
	}
	if !m.AutoKill.IsNull() && !m.AutoKill.IsUnknown() {
		var a serverAutoKillModel
		diags.Append(m.AutoKill.As(ctx, &a, basetypes.ObjectAsOptions{})...)
		p.autoKill = &client.ServerAutoKill{Enabled: a.Enabled.ValueBool(), Seconds: a.Seconds.ValueInt64()}
	}
	p.pinned = []int64{}
	if !m.PinnedCPUs.IsNull() {
		diags.Append(m.PinnedCPUs.ElementsAs(ctx, &p.pinned, false)...)
		sort.Slice(p.pinned, func(i, j int) bool { return p.pinned[i] < p.pinned[j] })
	}
	p.labels = map[string]string{}
	if !m.Labels.IsNull() {
		diags.Append(m.Labels.ElementsAs(ctx, &p.labels, false)...)
	}
	return p, diags
}

func (p *serverParts) apiLimits() client.ServerLimits {
	l := p.limits
	var io *int64
	if !l.IOWeight.IsNull() {
		v := l.IOWeight.ValueInt64()
		io = &v
	}
	return client.ServerLimits{
		CPU: l.CPU.ValueInt64(), Memory: l.Memory.ValueInt64(), MemoryOverhead: l.MemoryOverhead.ValueInt64(),
		Swap: l.Swap.ValueInt64(), Disk: l.Disk.ValueInt64(), IOWeight: io,
		Bandwidth: &client.ServerBandwidth{Upload: l.BandwidthUpload.ValueInt64(), Download: l.BandwidthDownload.ValueInt64()},
	}
}

func (p *serverParts) apiFeatures() client.ServerFeatureLimits {
	f := p.features
	return client.ServerFeatureLimits{
		Allocations: f.Allocations.ValueInt64(), Databases: f.Databases.ValueInt64(),
		Backups: f.Backups.ValueInt64(), Schedules: f.Schedules.ValueInt64(),
	}
}

func stringMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	out := map[string]string{}
	if m.IsNull() || m.IsUnknown() {
		return out, nil
	}
	diags := m.ElementsAs(ctx, &out, false)
	return out, diags
}

func stringSet(ctx context.Context, s types.Set) ([]string, diag.Diagnostics) {
	out := []string{}
	if s.IsNull() || s.IsUnknown() {
		return out, nil
	}
	diags := s.ElementsAs(ctx, &out, false)
	sort.Strings(out)
	return out, diags
}

func variableValues(m map[string]string) []client.ServerVariableValue {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]client.ServerVariableValue, 0, len(m))
	for _, k := range keys {
		out = append(out, client.ServerVariableValue{EnvVariable: k, Value: m[k]})
	}
	return out
}

func (r *serverResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg serverModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, diags := plan.parts(ctx)
	resp.Diagnostics.Append(diags...)
	vars, d := stringMap(ctx, plan.Variables)
	resp.Diagnostics.Append(d...)
	secrets, d := stringMap(ctx, cfg.SecretVariablesWO)
	resp.Diagnostics.Append(d...)
	additional, d := stringSet(ctx, plan.AdditionalAllocationUUIDs)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	for k, v := range secrets {
		vars[k] = v
	}
	body := client.CreateServerRequest{
		NodeUUID:                    plan.NodeUUID.ValueString(),
		OwnerUUID:                   plan.OwnerUUID.ValueString(),
		EggUUID:                     plan.EggUUID.ValueString(),
		BackupConfigurationUUID:     stringPtr(plan.BackupConfigurationUUID),
		AllocationUUID:              stringPtr(plan.AllocationUUID),
		AllocationUUIDs:             additional,
		StartOnCompletion:           plan.StartOnCompletion.ValueBool(),
		SkipInstaller:               plan.SkipInstaller.ValueBool(),
		ExternalID:                  stringPtr(plan.ExternalID),
		Name:                        plan.Name.ValueString(),
		Description:                 stringPtr(plan.Description),
		Limits:                      p.apiLimits(),
		PinnedCPUs:                  p.pinned,
		Startup:                     plan.Startup.ValueString(),
		Image:                       plan.Image.ValueString(),
		Labels:                      p.labels,
		Timezone:                    stringPtr(plan.Timezone),
		Trash:                       p.trash,
		HugepagesPassthroughEnabled: plan.HugepagesPassthroughEnabled.ValueBool(),
		KVMPassthroughEnabled:       plan.KVMPassthroughEnabled.ValueBool(),
		FeatureLimits:               p.apiFeatures(),
		Variables:                   variableValues(vars),
	}
	s, err := r.client.CreateServer(ctx, body)
	if client.IsConflict(err) {
		resp.Diagnostics.AddError("Allocation or external ID already in use",
			"Another server has one of the allocations, or the same external_id.\n\n"+err.Error())
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create server", err.Error())
		return
	}
	plan.ID = types.StringValue(s.UUID)
	// The ID is in state from here on, so a failure below leaves the server tainted
	// instead of unknown to Terraform.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), s.UUID)...)

	// Settings POST does not take.
	extra := client.UpdateServerRequest{}
	if p.autoKill != nil && (p.autoKill.Enabled || p.autoKill.Seconds != 30) {
		extra.AutoKill = p.autoKill
	}
	if v := plan.AutoStartBehavior.ValueString(); v != "unless_stopped" {
		extra.AutoStartBehavior = &v
	}
	if plan.Suspended.ValueBool() {
		t := true
		extra.Suspended = &t
	}
	if extra.AutoKill != nil || extra.AutoStartBehavior != nil || extra.Suspended != nil {
		if err := r.client.UpdateServer(ctx, s.UUID, extra); err != nil {
			resp.Diagnostics.AddError("Failed to set up server", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(r.read(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// read refreshes m from the panel.
func (r *serverResource) read(ctx context.Context, m *serverModel) diag.Diagnostics {
	_, diags := r.readOrGone(ctx, m)
	return diags
}

// readOrGone refreshes m from the panel and reports whether the server is gone.
func (r *serverResource) readOrGone(ctx context.Context, m *serverModel) (gone bool, diags diag.Diagnostics) {
	s, err := r.client.GetServer(ctx, m.ID.ValueString())
	if client.IsNotFound(err) {
		return true, diags
	}
	if err != nil {
		diags.AddError("Failed to read server", err.Error())
		return false, diags
	}
	diags.Append(m.fromAPI(ctx, s)...)
	diags.Append(r.readAllocations(ctx, m, s)...)
	if !m.Variables.IsNull() {
		diags.Append(r.readVariables(ctx, m)...)
	}
	return false, diags
}

func (m *serverModel) fromAPI(ctx context.Context, s *client.Server) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(s.UUID)
	m.UUIDShort = types.StringValue(s.UUIDShort)
	m.Name = types.StringValue(s.Name)
	m.Description = types.StringPointerValue(s.Description)
	m.ExternalID = types.StringPointerValue(s.ExternalID)
	m.NodeUUID = types.StringValue(s.Node.UUID)
	m.OwnerUUID = types.StringValue(s.Owner.UUID)
	m.EggUUID = types.StringValue(s.Egg.UUID)
	m.BackupConfigurationUUID = types.StringPointerValue(s.BackupConfigurationUUID())
	m.Startup = types.StringValue(s.Startup)
	m.Image = types.StringValue(s.Image)
	m.Timezone = types.StringPointerValue(s.Timezone)
	m.AutoStartBehavior = types.StringValue(s.AutoStartBehavior)
	m.HugepagesPassthroughEnabled = types.BoolValue(s.HugepagesPassthroughEnabled)
	m.KVMPassthroughEnabled = types.BoolValue(s.KVMPassthroughEnabled)
	m.Suspended = types.BoolValue(s.IsSuspended)
	m.Status = types.StringPointerValue(s.Status)
	m.Created = formatTime(s.Created)

	l := s.Limits
	bw := client.ServerBandwidth{}
	if l.Bandwidth != nil {
		bw = *l.Bandwidth
	}
	var d diag.Diagnostics
	m.Limits, d = types.ObjectValue(serverLimitsType, map[string]attr.Value{
		"cpu": types.Int64Value(l.CPU), "memory": types.Int64Value(l.Memory),
		"memory_overhead": types.Int64Value(l.MemoryOverhead), "swap": types.Int64Value(l.Swap),
		"disk": types.Int64Value(l.Disk), "io_weight": types.Int64PointerValue(l.IOWeight),
		"bandwidth_upload": types.Int64Value(bw.Upload), "bandwidth_download": types.Int64Value(bw.Download),
	})
	diags.Append(d...)
	f := s.FeatureLimits
	m.FeatureLimits, d = types.ObjectValue(serverFeatureLimitsType, map[string]attr.Value{
		"allocations": types.Int64Value(f.Allocations), "databases": types.Int64Value(f.Databases),
		"backups": types.Int64Value(f.Backups), "schedules": types.Int64Value(f.Schedules),
	})
	diags.Append(d...)
	m.AutoKill, d = types.ObjectValue(serverAutoKillType, map[string]attr.Value{
		"enabled": types.BoolValue(s.AutoKill.Enabled), "seconds": types.Int64Value(s.AutoKill.Seconds),
	})
	diags.Append(d...)
	m.Trash = types.ObjectNull(serverTrashType)
	if s.Trash != nil {
		m.Trash, d = types.ObjectValue(serverTrashType, map[string]attr.Value{
			"retention": types.Int64Value(s.Trash.Retention), "usage_threshold": types.Int64Value(s.Trash.UsageThreshold),
		})
		diags.Append(d...)
	}
	// Empty collections stay null when they were not written.
	if len(s.PinnedCPUs) > 0 || !m.PinnedCPUs.IsNull() {
		m.PinnedCPUs, d = types.SetValueFrom(ctx, types.Int64Type, append([]int64{}, s.PinnedCPUs...))
		diags.Append(d...)
	}
	if len(s.Labels) > 0 || !m.Labels.IsNull() {
		m.Labels, d = types.MapValueFrom(ctx, types.StringType, nonNilMap(s.Labels))
		diags.Append(d...)
	}
	return diags
}

// readAllocations finds the node allocations of the server. The panel lists a
// server's allocations by IP and port, so they are matched with the node's.
func (r *serverResource) readAllocations(ctx context.Context, m *serverModel, s *client.Server) diag.Diagnostics {
	var diags diag.Diagnostics
	assigned, err := r.client.ListServerAllocations(ctx, s.UUID)
	if err != nil {
		diags.AddError("Failed to read server allocations", err.Error())
		return diags
	}
	byAddr, err := r.nodeAllocationsByAddr(ctx, s.Node.UUID, assigned)
	if err != nil {
		diags.AddError("Failed to read node allocations", err.Error())
		return diags
	}
	m.AllocationUUID = types.StringNull()
	additional := []string{}
	for _, a := range assigned {
		uuid, ok := byAddr[allocKey(a.IP, a.Port)]
		if !ok {
			continue
		}
		if a.IsPrimary {
			m.AllocationUUID = types.StringValue(uuid)
		} else {
			additional = append(additional, uuid)
		}
	}
	if len(additional) > 0 || !m.AdditionalAllocationUUIDs.IsNull() {
		var d diag.Diagnostics
		m.AdditionalAllocationUUIDs, d = types.SetValueFrom(ctx, types.StringType, additional)
		diags.Append(d...)
	}
	return diags
}

func allocKey(ip string, port int64) string {
	return ip + "/" + strconv.FormatInt(port, 10)
}

// nodeAllocationsByAddr maps "ip/port" to node allocation UUID for the IPs of
// the given server allocations.
func (r *serverResource) nodeAllocationsByAddr(ctx context.Context, node string, assigned []client.ServerAllocation) (map[string]string, error) {
	out := map[string]string{}
	seen := map[string]bool{}
	for _, a := range assigned {
		if seen[a.IP] {
			continue
		}
		seen[a.IP] = true
		list, err := r.client.ListAllocations(ctx, node, a.IP)
		if err != nil {
			return nil, err
		}
		for _, n := range list {
			out[allocKey(n.IP, n.Port)] = n.UUID
		}
	}
	return out, nil
}

// readVariables refreshes the values of the managed variables.
func (r *serverResource) readVariables(ctx context.Context, m *serverModel) diag.Diagnostics {
	var diags diag.Diagnostics
	managed, d := stringMap(ctx, m.Variables)
	diags.Append(d...)
	all, err := r.client.ListServerVariables(ctx, m.ID.ValueString())
	if err != nil {
		diags.AddError("Failed to read server variables", err.Error())
		return diags
	}
	out := map[string]string{}
	for _, v := range all {
		if _, ok := managed[v.EnvVariable]; ok {
			out[v.EnvVariable] = v.Value
		}
	}
	m.Variables, d = types.MapValueFrom(ctx, types.StringType, out)
	diags.Append(d...)
	return diags
}

func (r *serverResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serverModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	gone, diags := r.readOrGone(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if gone {
		resp.State.RemoveResource(ctx)
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *serverResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg, state serverModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	p, diags := plan.parts(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	owner, egg, name := plan.OwnerUUID.ValueString(), plan.EggUUID.ValueString(), plan.Name.ValueString()
	startup, image := plan.Startup.ValueString(), plan.Image.ValueString()
	suspended := plan.Suspended.ValueBool()
	hugepages, kvm := plan.HugepagesPassthroughEnabled.ValueBool(), plan.KVMPassthroughEnabled.ValueBool()
	limits, features := p.apiLimits(), p.apiFeatures()
	body := client.UpdateServerRequest{
		OwnerUUID:                   &owner,
		EggUUID:                     &egg,
		BackupConfigurationUUID:     client.FromPtr(stringPtr(plan.BackupConfigurationUUID)),
		Suspended:                   &suspended,
		ExternalID:                  client.FromPtr(stringPtr(plan.ExternalID)),
		Name:                        &name,
		Description:                 client.FromPtr(stringPtr(plan.Description)),
		Limits:                      &limits,
		PinnedCPUs:                  &p.pinned,
		Startup:                     &startup,
		Image:                       &image,
		Labels:                      &p.labels,
		AutoKill:                    p.autoKill,
		Timezone:                    client.FromPtr(stringPtr(plan.Timezone)),
		Trash:                       client.FromPtr(p.trash),
		HugepagesPassthroughEnabled: &hugepages,
		KVMPassthroughEnabled:       &kvm,
		FeatureLimits:               &features,
	}
	autoStart := plan.AutoStartBehavior.ValueString()
	body.AutoStartBehavior = &autoStart
	if err := r.client.UpdateServer(ctx, id, body); err != nil {
		if client.IsConflict(err) {
			resp.Diagnostics.AddAttributeError(path.Root("external_id"), "External ID already in use", err.Error())
			return
		}
		resp.Diagnostics.AddError("Failed to update server", err.Error())
		return
	}

	resp.Diagnostics.Append(r.updateAllocations(ctx, id, &plan, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.updateVariables(ctx, id, &plan, &cfg, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.read(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// updateAllocations adds the new allocations, moves the primary one and then
// removes the allocations no longer listed.
func (r *serverResource) updateAllocations(ctx context.Context, id string, plan, state *serverModel) diag.Diagnostics {
	var diags diag.Diagnostics
	wantAdditional, d := stringSet(ctx, plan.AdditionalAllocationUUIDs)
	diags.Append(d...)
	haveAdditional, d := stringSet(ctx, state.AdditionalAllocationUUIDs)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	want, have := map[string]bool{}, map[string]bool{}
	for _, u := range wantAdditional {
		want[u] = true
	}
	for _, u := range haveAdditional {
		have[u] = true
	}
	if !plan.AllocationUUID.IsNull() {
		want[plan.AllocationUUID.ValueString()] = true
	}
	if !state.AllocationUUID.IsNull() {
		have[state.AllocationUUID.ValueString()] = true
	}
	primaryChanged := !plan.AllocationUUID.Equal(state.AllocationUUID)
	var add, remove []string
	for u := range want {
		if !have[u] {
			add = append(add, u)
		}
	}
	for u := range have {
		if !want[u] {
			remove = append(remove, u)
		}
	}
	if len(add) == 0 && len(remove) == 0 && !primaryChanged {
		return diags
	}
	sort.Strings(add)
	sort.Strings(remove)
	for _, u := range add {
		if err := r.client.AddServerAllocation(ctx, id, u); err != nil {
			diags.AddAttributeError(path.Root("additional_allocation_uuids"), "Failed to add allocation",
				fmt.Sprintf("Allocation %s: %s", u, err))
			return diags
		}
	}

	// Map node allocation UUIDs to the server's allocation entries.
	assigned, err := r.client.ListServerAllocations(ctx, id)
	if err != nil {
		diags.AddError("Failed to read server allocations", err.Error())
		return diags
	}
	byAddr, err := r.nodeAllocationsByAddr(ctx, plan.NodeUUID.ValueString(), assigned)
	if err != nil {
		diags.AddError("Failed to read node allocations", err.Error())
		return diags
	}
	entry := map[string]client.ServerAllocation{}
	for _, a := range assigned {
		if u, ok := byAddr[allocKey(a.IP, a.Port)]; ok {
			entry[u] = a
		}
	}

	if primaryChanged {
		if plan.AllocationUUID.IsNull() {
			for _, a := range assigned {
				if a.IsPrimary {
					if err := r.client.SetServerAllocationPrimary(ctx, id, a.UUID, false); err != nil {
						diags.AddError("Failed to clear primary allocation", err.Error())
						return diags
					}
				}
			}
		} else if a, ok := entry[plan.AllocationUUID.ValueString()]; ok {
			if err := r.client.SetServerAllocationPrimary(ctx, id, a.UUID, true); err != nil {
				diags.AddAttributeError(path.Root("allocation_uuid"), "Failed to set primary allocation", err.Error())
				return diags
			}
		}
	}
	for _, u := range remove {
		a, ok := entry[u]
		if !ok {
			continue
		}
		if err := r.client.RemoveServerAllocation(ctx, id, a.UUID); err != nil && !client.IsNotFound(err) {
			diags.AddError("Failed to remove allocation", fmt.Sprintf("Allocation %s: %s", u, err))
			return diags
		}
	}
	return diags
}

// updateVariables sends the managed variables, the secrets when they must be
// sent again, and the egg default for variables no longer written.
func (r *serverResource) updateVariables(ctx context.Context, id string, plan, cfg, state *serverModel) diag.Diagnostics {
	var diags diag.Diagnostics
	want, d := stringMap(ctx, plan.Variables)
	diags.Append(d...)
	had, d := stringMap(ctx, state.Variables)
	diags.Append(d...)
	secrets, d := stringMap(ctx, cfg.SecretVariablesWO)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	send := map[string]string{}
	for k, v := range want {
		if old, ok := had[k]; !ok || old != v || !plan.EggUUID.Equal(state.EggUUID) {
			send[k] = v
		}
	}
	if !plan.SecretVariablesVersion.Equal(state.SecretVariablesVersion) || !plan.EggUUID.Equal(state.EggUUID) {
		for k, v := range secrets {
			send[k] = v
		}
	}
	var dropped []string
	for k := range had {
		if _, ok := want[k]; !ok {
			dropped = append(dropped, k)
		}
	}
	if len(dropped) > 0 && plan.EggUUID.Equal(state.EggUUID) {
		all, err := r.client.ListServerVariables(ctx, id)
		if err != nil {
			diags.AddError("Failed to read server variables", err.Error())
			return diags
		}
		for _, v := range all {
			for _, k := range dropped {
				if v.EnvVariable == k {
					send[k] = ""
					if v.DefaultValue != nil {
						send[k] = *v.DefaultValue
					}
				}
			}
		}
	}
	if len(send) == 0 {
		return diags
	}
	if err := r.client.SetServerVariables(ctx, id, variableValues(send)); err != nil {
		diags.AddAttributeError(path.Root("variables"), "Failed to set server variables", err.Error())
	}
	return diags
}

func (r *serverResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serverModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.DeletionProtection.ValueBool() {
		resp.Diagnostics.AddError("Server is protected from deletion",
			fmt.Sprintf("Destroying server %q would delete its files on the node. To destroy it, set "+
				"deletion_protection = false, apply, and then destroy.", state.Name.ValueString()))
		return
	}
	err := r.client.DeleteServer(ctx, state.ID.ValueString(), state.ForceDelete.ValueBool(), state.DeleteBackups.ValueBool())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete server", err.Error()+
			"\n\nIf the node is gone for good, set force_delete = true, apply, and destroy again.")
	}
}

// ImportState takes the server's UUID. The settings Terraform keeps only in
// state get their defaults.
func (r *serverResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !isUUID(req.ID) {
		resp.Diagnostics.AddError("Invalid import ID", "Import a server by its UUID.")
		return
	}
	set := func(name string, v any) {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), v)...)
	}
	set("id", req.ID)
	set("start_on_completion", true)
	set("skip_installer", false)
	set("deletion_protection", true)
	set("delete_backups", false)
	set("force_delete", false)
}
