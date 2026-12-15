package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                   = (*nodeResource)(nil)
	_ resource.ResourceWithConfigure      = (*nodeResource)(nil)
	_ resource.ResourceWithImportState    = (*nodeResource)(nil)
	_ resource.ResourceWithValidateConfig = (*nodeResource)(nil)
)

// Defaults of the panel's node form (frontend/src/pages/admin/nodes/nodeFormValues.tsx).
const (
	defaultSFTPPort           = 2022
	defaultDeploymentEnabled  = true
	defaultMaintenanceEnabled = false
)

var httpURLRegexp = regexp.MustCompile(`^(?i)https?://[^/?#\s]+\S*$`)

func newNodeResource() resource.Resource {
	return &nodeResource{}
}

type nodeResource struct {
	client *client.Client
}

type nodeModel struct {
	ID                      types.String `tfsdk:"id"`
	Name                    types.String `tfsdk:"name"`
	LocationUUID            types.String `tfsdk:"location_uuid"`
	BackupConfigurationUUID types.String `tfsdk:"backup_configuration_uuid"`
	Description             types.String `tfsdk:"description"`
	URL                     urlValue     `tfsdk:"url"`
	PublicURL               urlValue     `tfsdk:"public_url"`
	WingsProxy              types.Bool   `tfsdk:"wings_proxy"`
	SFTPHost                types.String `tfsdk:"sftp_host"`
	SFTPPort                types.Int64  `tfsdk:"sftp_port"`
	Memory                  types.Int64  `tfsdk:"memory"`
	Disk                    types.Int64  `tfsdk:"disk"`
	DeploymentEnabled       types.Bool   `tfsdk:"deployment_enabled"`
	MaintenanceEnabled      types.Bool   `tfsdk:"maintenance_enabled"`
	Created                 types.String `tfsdk:"created"`
}

// fromAPI copies n into m. proxyURL turns a node UUID into the panel's Wings
// proxy URL for it. When public_url was not set and the panel's public_url is
// that proxy URL, the node is read as wings_proxy = true, so that importing such
// a node needs no public_url.
func (m *nodeModel) fromAPI(n *client.Node, proxyURL func(string) string) {
	m.ID = types.StringValue(n.UUID)
	m.Name = types.StringValue(n.Name)
	m.LocationUUID = types.StringValue(n.Location.UUID)
	m.BackupConfigurationUUID = types.StringPointerValue(n.BackupConfigurationUUID())
	m.Description = types.StringPointerValue(n.Description)
	m.URL = urlString(n.URL)
	switch {
	case n.PublicURL != nil && m.PublicURL.IsNull() && sameURL(*n.PublicURL, proxyURL(n.UUID)):
		m.WingsProxy = types.BoolValue(true)
		m.PublicURL = urlPointer(nil)
	default:
		m.WingsProxy = types.BoolValue(false)
		m.PublicURL = urlPointer(n.PublicURL)
	}
	m.SFTPHost = types.StringPointerValue(n.SFTPHost)
	m.SFTPPort = types.Int64Value(n.SFTPPort)
	m.Memory = types.Int64Value(n.Memory)
	m.Disk = types.Int64Value(n.Disk)
	m.DeploymentEnabled = types.BoolValue(n.DeploymentEnabled)
	m.MaintenanceEnabled = types.BoolValue(n.MaintenanceEnabled)
	m.Created = formatTime(n.Created)
}

func httpURLValidators() []validator.String {
	return []validator.String{
		stringvalidator.LengthBetween(3, 255),
		stringvalidator.RegexMatches(httpURLRegexp, "must be an http:// or https:// URL"),
	}
}

func (r *nodeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node"
}

func (r *nodeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A node is a machine that runs Wings. The panel makes a token for Wings when it creates " +
			"the node; this resource does not read or keep it. Connect Wings by pairing in the panel, " +
			"as before. Names are unique in the panel.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the node, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name of the node. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"location_uuid": schema.StringAttribute{
				Description: "UUID of the location the node belongs to. Changing it moves the node.",
				Required:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"backup_configuration_uuid": schema.StringAttribute{
				Description: "UUID of the backup configuration for the node's servers.",
				Optional:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"description": schema.StringAttribute{
				Description: "Description of the node.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"url": schema.StringAttribute{
				Description: "URL the panel uses to reach Wings, such as https://wings.example.com:8080. " +
					"Changing it needs the nodes.read-token permission as well as nodes.update.",
				Required:   true,
				CustomType: urlType{},
				Validators: httpURLValidators(),
			},
			"public_url": schema.StringAttribute{
				Description: "URL browsers use to reach Wings, if it differs from url. Conflicts with wings_proxy.",
				Optional:    true,
				CustomType:  urlType{},
				Validators:  httpURLValidators(),
			},
			"wings_proxy": schema.BoolAttribute{
				Description: "Whether browsers reach Wings through the panel's Wings proxy. When true, the provider " +
					"sets the node's public URL to <provider url>/wings-proxy/<id> after creating the node. " +
					"The panel must run with APP_ENABLE_WINGS_PROXY=true. Conflicts with public_url. Default: false.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"sftp_host": schema.StringAttribute{
				Description: "Host name shown to users for SFTP, if it differs from the host in url.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(3, 255)},
			},
			"sftp_port": schema.Int64Attribute{
				Description: fmt.Sprintf("Port of the Wings SFTP server. Default: %d.", defaultSFTPPort),
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultSFTPPort),
				Validators:  []validator.Int64{int64validator.Between(1, 65535)},
			},
			"memory": schema.Int64Attribute{
				Description: "Memory, in MiB, that servers on the node may use in total.",
				Required:    true,
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"disk": schema.Int64Attribute{
				Description: "Disk space, in MiB, that servers on the node may use in total.",
				Required:    true,
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"deployment_enabled": schema.BoolAttribute{
				Description: "Whether new servers can be placed on the node automatically. Default: true.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(defaultDeploymentEnabled),
			},
			"maintenance_enabled": schema.BoolAttribute{
				Description: "Whether the node is in maintenance mode. Default: false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(defaultMaintenanceEnabled),
			},
			"created": schema.StringAttribute{
				Description:   "Time the node was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *nodeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

// ValidateConfig refuses public_url together with wings_proxy = true.
func (r *nodeResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg nodeModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if cfg.WingsProxy.ValueBool() && !cfg.PublicURL.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("public_url"), "Conflicting attributes",
			"public_url cannot be set when wings_proxy is true: the provider sets the public URL to the panel's Wings proxy.")
	}
}

// proxyURL returns the URL of the panel's Wings proxy for the node.
func (r *nodeResource) proxyURL(uuid string) string {
	return nodeProxyURL(r.client, uuid)
}

// nodeProxyURL returns the URL of the Wings proxy of the panel c talks to, for
// the node with the given UUID (backend/src/lib.rs in the panel).
func nodeProxyURL(c *client.Client, uuid string) string {
	return strings.TrimRight(c.BaseURL().String(), "/") + "/wings-proxy/" + uuid
}

// publicURL returns what to send as the node's public URL.
func (r *nodeResource) publicURL(plan nodeModel, uuid string) *string {
	if plan.WingsProxy.ValueBool() {
		u := r.proxyURL(uuid)
		return &u
	}
	return stringPtr(plan.PublicURL.StringValue)
}

func (r *nodeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan nodeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	n, err := r.client.CreateNode(ctx, client.CreateNodeRequest{
		LocationUUID:            plan.LocationUUID.ValueString(),
		BackupConfigurationUUID: stringPtr(plan.BackupConfigurationUUID),
		Name:                    plan.Name.ValueString(),
		Description:             stringPtr(plan.Description),
		DeploymentEnabled:       plan.DeploymentEnabled.ValueBool(),
		MaintenanceEnabled:      plan.MaintenanceEnabled.ValueBool(),
		// With wings_proxy, the URL needs the UUID the panel picks, so it is set below.
		PublicURL: stringPtr(plan.PublicURL.StringValue),
		URL:       plan.URL.ValueString(),
		SFTPHost:  stringPtr(plan.SFTPHost),
		SFTPPort:  plan.SFTPPort.ValueInt64(),
		Memory:    plan.Memory.ValueInt64(),
		Disk:      plan.Disk.ValueInt64(),
	})
	if client.IsConflict(err) {
		summary, detail := existsError("node", plan.Name.ValueString(), err)
		resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create node", err.Error())
		return
	}

	if plan.WingsProxy.ValueBool() {
		err := r.client.UpdateNode(ctx, n.UUID, client.UpdateNodeRequest{
			PublicURL: client.Value(r.proxyURL(n.UUID)),
		})
		if err == nil {
			n, err = r.client.GetNode(ctx, n.UUID)
		}
		if err != nil {
			// Keep the node in state, so that the next apply finishes it instead of
			// creating another one with the same name.
			state := plan
			state.fromAPI(n, r.proxyURL)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			resp.Diagnostics.AddError("Failed to point the node at the Wings proxy",
				"The node was created, but setting its public URL failed. Apply again to retry.\n\n"+err.Error())
			return
		}
	}

	plan.fromAPI(n, r.proxyURL)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *nodeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state nodeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	n, err := r.client.GetNode(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read node", err.Error())
		return
	}

	state.fromAPI(n, r.proxyURL)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *nodeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state nodeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Send every attribute. A null in the plan clears the field in the panel.
	update := client.UpdateNodeRequest{
		LocationUUID:            client.Value(plan.LocationUUID.ValueString()),
		BackupConfigurationUUID: client.FromPtr(stringPtr(plan.BackupConfigurationUUID)),
		Name:                    client.Value(plan.Name.ValueString()),
		Description:             client.FromPtr(stringPtr(plan.Description)),
		DeploymentEnabled:       client.Value(plan.DeploymentEnabled.ValueBool()),
		MaintenanceEnabled:      client.Value(plan.MaintenanceEnabled.ValueBool()),
		PublicURL:               client.FromPtr(r.publicURL(plan, state.ID.ValueString())),
		SFTPHost:                client.FromPtr(stringPtr(plan.SFTPHost)),
		SFTPPort:                client.Value(plan.SFTPPort.ValueInt64()),
		Memory:                  client.Value(plan.Memory.ValueInt64()),
		Disk:                    client.Value(plan.Disk.ValueInt64()),
	}
	// Only send url when it changes: the panel asks for nodes.read-token then.
	urlChanged := !sameURL(plan.URL.ValueString(), state.URL.ValueString())
	if urlChanged {
		update.URL = client.Value(plan.URL.ValueString())
	}

	id := state.ID.ValueString()
	err := r.client.UpdateNode(ctx, id, update)
	switch {
	case err == nil:
	case client.IsConflict(err):
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Node name already in use",
			fmt.Sprintf("Another node is named %q.\n\n%s", plan.Name.ValueString(), err))
		return
	case client.IsForbidden(err) && urlChanged:
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Not allowed to change the node URL",
			"The panel lets only API keys with the nodes.read-token permission change a node's URL, "+
				"because Wings at the new URL receives the node token.\n\n"+err.Error())
		return
	default:
		resp.Diagnostics.AddError("Failed to update node", err.Error())
		return
	}

	// PATCH returns an empty body, so read the node back.
	n, err := r.client.GetNode(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read node after update", err.Error())
		return
	}
	plan.fromAPI(n, r.proxyURL)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *nodeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state nodeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteNode(ctx, state.ID.ValueString())
	switch {
	case err == nil, client.IsNotFound(err):
	case strings.Contains(err.Error(), "node has servers"):
		resp.Diagnostics.AddError("Node still has servers",
			"The panel does not delete a node while servers are on it. "+
				"Move or delete the servers first.\n\n"+err.Error())
	default:
		resp.Diagnostics.AddError("Failed to delete node", err.Error())
	}
}

// ImportState accepts a UUID or a node name.
func (r *nodeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "node", r.client.FindNodeByName,
		func(n *client.Node) string { return n.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
