package provider

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                   = (*systemBackupPolicyResource)(nil)
	_ resource.ResourceWithConfigure      = (*systemBackupPolicyResource)(nil)
	_ resource.ResourceWithImportState    = (*systemBackupPolicyResource)(nil)
	_ resource.ResourceWithValidateConfig = (*systemBackupPolicyResource)(nil)
)

// Defaults of the panel's policy form
// (frontend/src/pages/admin/system-backup-policies/systemBackupPolicyFormValues.tsx).
const (
	defaultPolicyKind        = "server"
	defaultPolicyCron        = "0 0 0 * * *"
	defaultPolicyParallelism = 2
)

const (
	policyKindServer   = "server"
	policyKindDatabase = "database_instance"
)

var retentionAttrTypes = map[string]attr.Type{
	"count": types.Int64Type, "days": types.Int64Type, "daily": types.Int64Type,
	"weekly": types.Int64Type, "monthly": types.Int64Type, "yearly": types.Int64Type,
}

func newSystemBackupPolicyResource() resource.Resource {
	return &systemBackupPolicyResource{}
}

type systemBackupPolicyResource struct {
	client *client.Client
}

type systemBackupPolicyModel struct {
	ID                      types.String `tfsdk:"id"`
	Name                    types.String `tfsdk:"name"`
	Description             types.String `tfsdk:"description"`
	BackupConfigurationUUID types.String `tfsdk:"backup_configuration_uuid"`
	Enabled                 types.Bool   `tfsdk:"enabled"`
	Kind                    types.String `tfsdk:"kind"`
	Cron                    types.String `tfsdk:"cron"`
	Retention               types.Object `tfsdk:"retention"`
	Parallelism             types.Int64  `tfsdk:"parallelism"`
	LocationUUIDs           types.Set    `tfsdk:"location_uuids"`
	NodeUUIDs               types.Set    `tfsdk:"node_uuids"`
	ServerUUIDs             types.Set    `tfsdk:"server_uuids"`
	DatabaseAgentHostUUIDs  types.Set    `tfsdk:"database_agent_host_uuids"`
	DeleteBackups           types.Bool   `tfsdk:"delete_backups"`
	Created                 types.String `tfsdk:"created"`
}

type retentionModel struct {
	Count   types.Int64 `tfsdk:"count"`
	Days    types.Int64 `tfsdk:"days"`
	Daily   types.Int64 `tfsdk:"daily"`
	Weekly  types.Int64 `tfsdk:"weekly"`
	Monthly types.Int64 `tfsdk:"monthly"`
	Yearly  types.Int64 `tfsdk:"yearly"`
}

// policyTargetSet ties a set attribute to the panel's sub-route for it.
type policyTargetSet struct {
	attr   string
	target client.SystemBackupPolicyTarget
	get    func(*systemBackupPolicyModel) *types.Set
	total  func(*client.SystemBackupPolicy) int64
}

var policyTargetSets = []policyTargetSet{
	{"location_uuids", client.PolicyLocations,
		func(m *systemBackupPolicyModel) *types.Set { return &m.LocationUUIDs },
		func(p *client.SystemBackupPolicy) int64 { return p.TotalLocations }},
	{"node_uuids", client.PolicyNodes,
		func(m *systemBackupPolicyModel) *types.Set { return &m.NodeUUIDs },
		func(p *client.SystemBackupPolicy) int64 { return p.TotalNodes }},
	{"server_uuids", client.PolicyServers,
		func(m *systemBackupPolicyModel) *types.Set { return &m.ServerUUIDs },
		func(p *client.SystemBackupPolicy) int64 { return p.TotalServers }},
	{"database_agent_host_uuids", client.PolicyDatabaseAgentHosts,
		func(m *systemBackupPolicyModel) *types.Set { return &m.DatabaseAgentHostUUIDs },
		func(p *client.SystemBackupPolicy) int64 { return p.TotalDatabaseAgentHosts }},
}

func (r *systemBackupPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_backup_policy"
}

func retentionAttr(desc string) schema.Int64Attribute {
	return int64Default(desc+" 0 turns the rule off. Default: 0.", 0, int64validator.Between(0, 2147483647))
}

func targetSetAttr(desc string) schema.SetAttribute {
	return schema.SetAttribute{
		Description: desc + " Default: none.",
		ElementType: types.StringType,
		Optional:    true,
		Computed:    true,
		Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, nil)),
		Validators:  []validator.Set{setvalidator.ValueStringsAre(uuidValidator())},
	}
}

func (r *systemBackupPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	zeros := map[string]attr.Value{}
	for k := range retentionAttrTypes {
		zeros[k] = types.Int64Value(0)
	}
	resp.Schema = schema.Schema{
		Description: "A system backup policy makes backups on a schedule, set by an admin, of the servers " +
			"(kind = \"server\") or the databases (kind = \"database_instance\") it targets. Targets are " +
			"locations, nodes, single servers and database agent hosts. The policy owns its target lists: " +
			"targets attached in the panel but missing here are detached on the next apply. Names are unique.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the policy, chosen by the panel.",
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
			"backup_configuration_uuid": schema.StringAttribute{
				Description: "UUID of the backup configuration the backups go to. Unset means each target's own " +
					"backup configuration. Database policies cannot use a btrfs or zfs configuration.",
				Optional:   true,
				Validators: []validator.String{uuidValidator()},
			},
			"enabled": boolDefault("Whether the policy runs on its schedule. Default: true.", true),
			"kind": schema.StringAttribute{
				Description: "What the policy backs up: server (server files) or database_instance (databases). " +
					"The panel cannot change it, so changing it replaces the policy. Default: server.",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString(defaultPolicyKind),
				Validators:    []validator.String{stringvalidator.OneOf(policyKindServer, policyKindDatabase)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"cron": schema.StringAttribute{
				Description: "Schedule as a cron expression with 5 to 7 fields: seconds are optional in front " +
					"and years at the end, such as \"0 0 3 * * *\" for 03:00 every day. Default: \"0 0 0 * * *\".",
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString(defaultPolicyCron),
				Validators: []validator.String{cronFieldsValidator{}},
			},
			"retention": schema.SingleNestedAttribute{
				Description: "Which backups of each target to keep. A backup is kept while any rule keeps it, and the others are " +
					"deleted. All zeros (the default) keep every backup.",
				Optional: true,
				Computed: true,
				Default:  objectdefault.StaticValue(types.ObjectValueMust(retentionAttrTypes, zeros)),
				Attributes: map[string]schema.Attribute{
					"count":   retentionAttr("Keeps this many of the newest backups."),
					"days":    retentionAttr("Keeps the backups made in this many last days."),
					"daily":   retentionAttr("Keeps the newest backup of each of this many days that have backups."),
					"weekly":  retentionAttr("Keeps the newest backup of each of this many weeks that have backups."),
					"monthly": retentionAttr("Keeps the newest backup of each of this many months that have backups."),
					"yearly":  retentionAttr("Keeps the newest backup of each of this many years that have backups."),
				},
			},
			"parallelism": int64Default("How many backups run at the same time. Default: 2.",
				defaultPolicyParallelism, int64validator.Between(1, 100)),
			"location_uuids": targetSetAttr("UUIDs of the locations whose servers the policy backs up."),
			"node_uuids": targetSetAttr("UUIDs of the nodes whose servers the policy backs up. Only for " +
				"kind = \"server\"."),
			"server_uuids": targetSetAttr("UUIDs of single servers the policy backs up."),
			"database_agent_host_uuids": targetSetAttr("UUIDs of the database agent hosts whose databases the " +
				"policy backs up. Only for kind = \"database_instance\"."),
			"delete_backups": boolDefault("Whether destroying the policy also deletes the backups it made. "+
				"Default: false, which keeps them.", false),
			"created": schema.StringAttribute{
				Description:   "Time the policy was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// cronFieldsValidator applies the panel form's check: 5 to 7 fields. The panel
// checks the fields themselves.
type cronFieldsValidator struct{}

func (cronFieldsValidator) Description(context.Context) string {
	return "must be a cron expression with 5 to 7 fields"
}

func (v cronFieldsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v cronFieldsValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s := req.ConfigValue.ValueString()
	if n := len(strings.Fields(s)); n < 5 || n > 7 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid cron expression",
			fmt.Sprintf("%q has %d fields; write 5 to 7, such as \"0 0 3 * * *\".", s, n))
	}
}

var cronNameRegexp = regexp.MustCompile(`(?i)\b(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec|sun|mon|tue|wed|thu|fri|sat)\b`)

var cronNames = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10,
	"nov": 11, "dec": 12, "sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
}

// normalizeCron writes a cron expression the way the panel stores it: the panel
// trims it and turns month and weekday names into numbers ("MON" becomes "1").
// Runs of spaces are kept by the panel; they are collapsed here only to compare.
func normalizeCron(s string) string {
	s = cronNameRegexp.ReplaceAllStringFunc(s, func(n string) string {
		return strconv.Itoa(cronNames[strings.ToLower(n)])
	})
	return strings.Join(strings.Fields(s), " ")
}

// ValidateConfig rejects targets the panel does not allow for the kind.
func (r *systemBackupPolicyResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg systemBackupPolicyModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.Kind.IsUnknown() {
		return
	}
	kind := defaultPolicyKind
	if !cfg.Kind.IsNull() {
		kind = cfg.Kind.ValueString()
	}
	notEmpty := func(s types.Set) bool { return !s.IsNull() && !s.IsUnknown() && len(s.Elements()) > 0 }
	if kind != policyKindServer && notEmpty(cfg.NodeUUIDs) {
		resp.Diagnostics.AddAttributeError(path.Root("node_uuids"), "Nodes need a server policy",
			fmt.Sprintf("The panel attaches nodes only to policies with kind = %q.", policyKindServer))
	}
	if kind != policyKindDatabase && notEmpty(cfg.DatabaseAgentHostUUIDs) {
		resp.Diagnostics.AddAttributeError(path.Root("database_agent_host_uuids"), "Database agent hosts need a database policy",
			fmt.Sprintf("The panel attaches database agent hosts only to policies with kind = %q.", policyKindDatabase))
	}
}

func (r *systemBackupPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func (m *systemBackupPolicyModel) retention(ctx context.Context) (client.BackupRetention, diag.Diagnostics) {
	var rm retentionModel
	diags := m.Retention.As(ctx, &rm, basetypes.ObjectAsOptions{})
	return client.BackupRetention{
		Count: rm.Count.ValueInt64(), Days: rm.Days.ValueInt64(), Daily: rm.Daily.ValueInt64(),
		Weekly: rm.Weekly.ValueInt64(), Monthly: rm.Monthly.ValueInt64(), Yearly: rm.Yearly.ValueInt64(),
	}, diags
}

// fromAPI copies a panel response into m. The cron expression keeps the
// configured spelling when the panel stores the same schedule in another form.
func (m *systemBackupPolicyModel) fromAPI(p *client.SystemBackupPolicy) diag.Diagnostics {
	m.ID = types.StringValue(p.UUID)
	m.Name = types.StringValue(p.Name)
	m.Description = types.StringPointerValue(p.Description)
	m.BackupConfigurationUUID = types.StringPointerValue(p.BackupConfigurationUUID())
	m.Enabled = types.BoolValue(p.Enabled)
	m.Kind = types.StringValue(p.Kind)
	if m.Cron.IsNull() || m.Cron.IsUnknown() || normalizeCron(m.Cron.ValueString()) != normalizeCron(p.Cron) {
		m.Cron = types.StringValue(p.Cron)
	}
	rt := p.Retention
	var diags diag.Diagnostics
	m.Retention, diags = types.ObjectValue(retentionAttrTypes, map[string]attr.Value{
		"count": types.Int64Value(rt.Count), "days": types.Int64Value(rt.Days), "daily": types.Int64Value(rt.Daily),
		"weekly": types.Int64Value(rt.Weekly), "monthly": types.Int64Value(rt.Monthly), "yearly": types.Int64Value(rt.Yearly),
	})
	m.Parallelism = types.Int64Value(p.Parallelism)
	m.Created = formatTime(p.Created)
	return diags
}

// readTargets reads every target list into m. The policy's total_* counts let it
// skip the lists that are empty.
func (r *systemBackupPolicyResource) readTargets(ctx context.Context, m *systemBackupPolicyModel, p *client.SystemBackupPolicy) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, t := range policyTargetSets {
		var uuids []string
		if t.total(p) > 0 {
			var err error
			uuids, err = r.client.SystemBackupPolicyTargets(ctx, p.UUID, t.target)
			if err != nil {
				diags.AddAttributeError(path.Root(t.attr), "Failed to read policy targets", err.Error())
				continue
			}
		}
		set, d := types.SetValueFrom(ctx, types.StringType, nonNilSlice(uuids))
		diags.Append(d...)
		*t.get(m) = set
	}
	return diags
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// read reads the policy and its targets into m. gone is true on a 404.
func (r *systemBackupPolicyResource) read(ctx context.Context, m *systemBackupPolicyModel) (gone bool, diags diag.Diagnostics) {
	p, err := r.client.GetSystemBackupPolicy(ctx, m.ID.ValueString())
	if client.IsNotFound(err) {
		return true, diags
	}
	if err != nil {
		diags.AddError("Failed to read system backup policy", err.Error())
		return false, diags
	}
	diags.Append(m.fromAPI(p)...)
	diags.Append(r.readTargets(ctx, m, p)...)
	return false, diags
}

// syncTargets detaches the targets in from that are not in to, then attaches
// the ones in to that are not in from.
func (r *systemBackupPolicyResource) syncTargets(ctx context.Context, id string, from, to *systemBackupPolicyModel) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, t := range policyTargetSets {
		var have []string
		if from != nil {
			var d diag.Diagnostics
			have, d = stringSet(ctx, *t.get(from))
			diags.Append(d...)
		}
		want, d := stringSet(ctx, *t.get(to))
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		wantSet := map[string]bool{}
		for _, u := range want {
			wantSet[u] = true
		}
		haveSet := map[string]bool{}
		for _, u := range have {
			haveSet[u] = true
			if wantSet[u] {
				continue
			}
			err := r.client.RemoveSystemBackupPolicyTarget(ctx, id, t.target, u)
			if err != nil && !client.IsNotFound(err) {
				diags.AddAttributeError(path.Root(t.attr), "Failed to detach policy target", err.Error())
			}
		}
		for _, u := range want {
			if haveSet[u] {
				continue
			}
			err := r.client.AddSystemBackupPolicyTarget(ctx, id, t.target, u)
			if err != nil && !client.IsConflict(err) {
				diags.AddAttributeError(path.Root(t.attr), "Failed to attach policy target",
					fmt.Sprintf("%s: %s", u, err))
			}
		}
	}
	return diags
}

func (r *systemBackupPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemBackupPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	retention, diags := plan.retention(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := client.SystemBackupPolicyRequest{
		Name:                    plan.Name.ValueString(),
		Description:             stringPtr(plan.Description),
		BackupConfigurationUUID: stringPtr(plan.BackupConfigurationUUID),
		Enabled:                 plan.Enabled.ValueBool(),
		Kind:                    plan.Kind.ValueString(),
		Cron:                    plan.Cron.ValueString(),
		Retention:               retention,
		Parallelism:             plan.Parallelism.ValueInt64(),
	}
	p, err := r.client.CreateSystemBackupPolicy(ctx, body)
	if client.IsConflict(err) {
		summary, detail := existsError("system backup policy", body.Name, err)
		resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create system backup policy", err.Error())
		return
	}

	// The policy exists now: keep it in state even if attaching a target fails.
	state := plan
	resp.Diagnostics.Append(state.fromAPI(p)...)
	resp.Diagnostics.Append(r.syncTargets(ctx, p.UUID, nil, &plan)...)
	_, diags = r.read(ctx, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *systemBackupPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemBackupPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	gone, diags := r.read(ctx, &state)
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

func (r *systemBackupPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state systemBackupPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	retention, diags := plan.retention(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	body := client.SystemBackupPolicyUpdate{
		Name:                    plan.Name.ValueString(),
		Description:             client.FromPtr(stringPtr(plan.Description)),
		BackupConfigurationUUID: client.FromPtr(stringPtr(plan.BackupConfigurationUUID)),
		Enabled:                 plan.Enabled.ValueBool(),
		Cron:                    plan.Cron.ValueString(),
		Retention:               retention,
		Parallelism:             plan.Parallelism.ValueInt64(),
	}
	if err := r.client.UpdateSystemBackupPolicy(ctx, id, body); err != nil {
		if client.IsConflict(err) {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "System backup policy name already in use",
				fmt.Sprintf("Another system backup policy is named %q.\n\n%s", body.Name, err))
			return
		}
		resp.Diagnostics.AddError("Failed to update system backup policy", err.Error())
		return
	}
	resp.Diagnostics.Append(r.syncTargets(ctx, id, &state, &plan)...)

	// Store what the panel has, so that a failed attach shows up as a diff.
	out := plan
	gone, diags := r.read(ctx, &out)
	resp.Diagnostics.Append(diags...)
	if gone {
		resp.Diagnostics.AddError("System backup policy disappeared", "The panel no longer has the policy after the update.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}

func (r *systemBackupPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state systemBackupPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteSystemBackupPolicy(ctx, state.ID.ValueString(), state.DeleteBackups.ValueBool())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete system backup policy", err.Error())
	}
}

// ImportState accepts a UUID or a name. delete_backups starts as false.
func (r *systemBackupPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "system backup policy", r.client.FindSystemBackupPolicyByName,
		func(p *client.SystemBackupPolicy) string { return p.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("delete_backups"), false)...)
}
