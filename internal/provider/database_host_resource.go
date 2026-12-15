package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                     = (*databaseHostResource)(nil)
	_ resource.ResourceWithConfigure        = (*databaseHostResource)(nil)
	_ resource.ResourceWithImportState      = (*databaseHostResource)(nil)
	_ resource.ResourceWithConfigValidators = (*databaseHostResource)(nil)
)

func newDatabaseHostResource() resource.Resource {
	return &databaseHostResource{}
}

type databaseHostResource struct {
	client *client.Client
}

type databaseHostModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	Type               types.String `tfsdk:"type"`
	DeploymentEnabled  types.Bool   `tfsdk:"deployment_enabled"`
	MaintenanceEnabled types.Bool   `tfsdk:"maintenance_enabled"`
	PublicHost         types.String `tfsdk:"public_host"`
	PublicPort         types.Int64  `tfsdk:"public_port"`
	Host               types.String `tfsdk:"host"`
	Port               types.Int64  `tfsdk:"port"`
	Username           types.String `tfsdk:"username"`
	PasswordWO         types.String `tfsdk:"password_wo"`
	ConnectionStringWO types.String `tfsdk:"connection_string_wo"`
	CredentialsVersion types.Int64  `tfsdk:"credentials_version"`
	ForceDelete        types.Bool   `tfsdk:"force_delete"`
	Created            types.String `tfsdk:"created"`
}

func (r *databaseHostResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database_host"
}

func (r *databaseHostResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A MySQL, PostgreSQL or MongoDB server that the panel creates server databases on. Give " +
			"the panel's account either as host, port, username and password_wo, or as " +
			"connection_string_wo. The secrets are write-only. Link the host to locations or nodes with " +
			"calagopus_location_database_host and calagopus_node_database_host.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the database host, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"type": schema.StringAttribute{
				Description:   "Database server: mysql (MySQL and MariaDB), postgres or mongodb. Changing it replaces the host.",
				Required:      true,
				Validators:    []validator.String{stringvalidator.OneOf("mysql", "postgres", "mongodb")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"deployment_enabled":  boolDefault("Whether new server databases may go on this host. Default: true.", true),
			"maintenance_enabled": boolDefault("Whether the host is in maintenance. Default: false.", false),
			"public_host": schema.StringAttribute{
				Description: "Host name that users connect to, if it differs from host.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(3, 255)},
			},
			"public_port": schema.Int64Attribute{
				Description: "Port that users connect to, if it differs from port.",
				Optional:    true,
				Validators:  []validator.Int64{int64validator.Between(1, 65535)},
			},
			"host": schema.StringAttribute{
				Description: "Host name the panel connects to.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"port": schema.Int64Attribute{
				Description: "Port the panel connects to.",
				Optional:    true,
				Validators:  []validator.Int64{int64validator.Between(1, 65535)},
			},
			"username": schema.StringAttribute{
				Description: "Account the panel uses. It needs rights to create databases and users.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"password_wo": schema.StringAttribute{
				Description: "Password of the account. Write-only: sent on create, when host, port or username " +
					"change and when credentials_version changes, never kept in state.",
				Optional:   true,
				Sensitive:  true,
				WriteOnly:  true,
				Validators: []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"connection_string_wo": schema.StringAttribute{
				Description: "Connection URL with the account in it, such as mysql://user:password@db:3306. " +
					"The panel hides all of it, so host, port and username stay unset. Write-only: sent on " +
					"create and when credentials_version changes.",
				Optional:   true,
				Sensitive:  true,
				WriteOnly:  true,
				Validators: []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"credentials_version": schema.Int64Attribute{
				Description: "Change this number to send the write-only credentials again.",
				Optional:    true,
			},
			"force_delete": boolDefault("Whether destroying the host first deletes the server databases on it. "+
				"Without it the panel refuses while databases exist. Default: false.", false),
			"created": schema.StringAttribute{
				Description:   "Time the host was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *databaseHostResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("host"), path.MatchRoot("connection_string_wo")),
		resourcevalidator.RequiredTogether(path.MatchRoot("host"), path.MatchRoot("port"),
			path.MatchRoot("username"), path.MatchRoot("password_wo")),
	}
}

func (r *databaseHostResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func (m *databaseHostModel) request(cfg *databaseHostModel, withCredentials bool) client.DatabaseHostRequest {
	req := client.DatabaseHostRequest{
		Name:               m.Name.ValueString(),
		Type:               m.Type.ValueString(),
		DeploymentEnabled:  m.DeploymentEnabled.ValueBool(),
		MaintenanceEnabled: m.MaintenanceEnabled.ValueBool(),
		PublicHost:         stringPtr(m.PublicHost),
		PublicPort:         m.PublicPort.ValueInt64Pointer(),
	}
	if !withCredentials {
		return req
	}
	if !cfg.ConnectionStringWO.IsNull() {
		req.Credentials = &client.DatabaseCredentials{Type: "connection_string", ConnectionString: stringPtr(cfg.ConnectionStringWO)}
	} else {
		req.Credentials = &client.DatabaseCredentials{
			Type: "details", Host: stringPtr(m.Host), Port: m.Port.ValueInt64Pointer(),
			Username: stringPtr(m.Username), Password: stringPtr(cfg.PasswordWO),
		}
	}
	return req
}

func (m *databaseHostModel) fromAPI(h *client.DatabaseHost) {
	m.ID = types.StringValue(h.UUID)
	m.Name = types.StringValue(h.Name)
	m.Type = types.StringValue(h.Type)
	m.DeploymentEnabled = types.BoolValue(h.DeploymentEnabled)
	m.MaintenanceEnabled = types.BoolValue(h.MaintenanceEnabled)
	m.PublicHost = types.StringPointerValue(h.PublicHost)
	m.PublicPort = types.Int64PointerValue(h.PublicPort)
	m.Host, m.Port, m.Username = types.StringNull(), types.Int64Null(), types.StringNull()
	if h.Credentials.Type == "details" {
		m.Host = types.StringPointerValue(h.Credentials.Host)
		m.Port = types.Int64PointerValue(h.Credentials.Port)
		m.Username = types.StringPointerValue(h.Credentials.Username)
	}
	m.PasswordWO, m.ConnectionStringWO = types.StringNull(), types.StringNull()
	m.Created = formatTime(h.Created)
}

func (r *databaseHostResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg databaseHostModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := plan.request(&cfg, true)
	h, err := r.client.CreateDatabaseHost(ctx, body)
	if client.IsConflict(err) {
		summary, detail := existsError("database host", body.Name, err)
		resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create database host", err.Error())
		return
	}
	plan.fromAPI(h)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *databaseHostResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state databaseHostModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := r.client.GetDatabaseHost(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read database host", err.Error())
		return
	}
	state.fromAPI(h)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *databaseHostResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg, state databaseHostModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The panel replaces the credentials as a whole, so they are sent only when
	// something in them changed.
	credentialsChanged := !plan.CredentialsVersion.Equal(state.CredentialsVersion) ||
		!plan.Host.Equal(state.Host) || !plan.Port.Equal(state.Port) || !plan.Username.Equal(state.Username)
	id := state.ID.ValueString()
	body := plan.request(&cfg, credentialsChanged)
	if err := r.client.UpdateDatabaseHost(ctx, id, body); err != nil {
		if client.IsConflict(err) {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Database host name already in use",
				fmt.Sprintf("Another database host is named %q.\n\n%s", body.Name, err))
			return
		}
		resp.Diagnostics.AddError("Failed to update database host", err.Error())
		return
	}
	h, err := r.client.GetDatabaseHost(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read database host after update", err.Error())
		return
	}
	plan.fromAPI(h)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *databaseHostResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state databaseHostModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteDatabaseHost(ctx, state.ID.ValueString(), state.ForceDelete.ValueBool())
	if client.IsConflict(err) {
		resp.Diagnostics.AddError("Database host still has databases",
			"The panel refuses to delete a host with server databases on it. Delete the databases, or set "+
				"force_delete = true and apply to delete them with the host.\n\n"+err.Error())
		return
	}
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete database host", err.Error())
	}
}

// ImportState accepts a UUID or a name. The secrets cannot be imported.
func (r *databaseHostResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "database host", r.client.FindDatabaseHostByName,
		func(h *client.DatabaseHost) string { return h.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("force_delete"), false)...)
}

// databaseHostLinkResource is calagopus_location_database_host and
// calagopus_node_database_host: one database host linked to one location or node.
type databaseHostLinkResource struct {
	client *client.Client
	parent client.DatabaseHostParent
	kind   string // "location" or "node"
}

type databaseHostLinkModel struct {
	ID               types.String `tfsdk:"id"`
	ParentUUID       types.String `tfsdk:"-"`
	DatabaseHostUUID types.String `tfsdk:"database_host_uuid"`
}

func newLocationDatabaseHostResource() resource.Resource {
	return &databaseHostLinkResource{parent: client.LocationDatabaseHosts, kind: "location"}
}

func newNodeDatabaseHostResource() resource.Resource {
	return &databaseHostLinkResource{parent: client.NodeDatabaseHosts, kind: "node"}
}

func (r *databaseHostLinkResource) parentAttr() string { return r.kind + "_uuid" }

func (r *databaseHostLinkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind + "_database_host"
}

func (r *databaseHostLinkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: fmt.Sprintf("Lets servers of a %[1]s create databases on a database host. Changing "+
			"either UUID replaces the link; removing it does not touch existing databases.", r.kind),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   fmt.Sprintf("<%s UUID>/<database host UUID>.", r.kind),
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			r.parentAttr(): schema.StringAttribute{
				Description:   fmt.Sprintf("UUID of the %s.", r.kind),
				Required:      true,
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"database_host_uuid": schema.StringAttribute{
				Description:   "UUID of the database host.",
				Required:      true,
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *databaseHostLinkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

// get and set read the model by hand, since the parent attribute's name
// depends on the resource.
func (r *databaseHostLinkResource) get(ctx context.Context, src interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}) (databaseHostLinkModel, diag.Diagnostics) {
	var m databaseHostLinkModel
	var diags diag.Diagnostics
	diags.Append(src.GetAttribute(ctx, path.Root("id"), &m.ID)...)
	diags.Append(src.GetAttribute(ctx, path.Root(r.parentAttr()), &m.ParentUUID)...)
	diags.Append(src.GetAttribute(ctx, path.Root("database_host_uuid"), &m.DatabaseHostUUID)...)
	return m, diags
}

func (r *databaseHostLinkResource) set(ctx context.Context, st *tfsdk.State, parent, host string) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.Append(st.SetAttribute(ctx, path.Root("id"), parent+"/"+host)...)
	diags.Append(st.SetAttribute(ctx, path.Root(r.parentAttr()), parent)...)
	diags.Append(st.SetAttribute(ctx, path.Root("database_host_uuid"), host)...)
	return diags
}

func (r *databaseHostLinkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	m, diags := r.get(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	parent, host := m.ParentUUID.ValueString(), m.DatabaseHostUUID.ValueString()
	err := r.client.LinkDatabaseHost(ctx, r.parent, parent, host)
	if client.IsConflict(err) {
		resp.Diagnostics.AddError("Database host already linked",
			fmt.Sprintf("The database host is already linked to this %s. Import the link with:\n\n"+
				"  terraform import <address> %s/%s", r.kind, parent, host))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to link database host", err.Error())
		return
	}
	resp.Diagnostics.Append(r.set(ctx, &resp.State, parent, host)...)
}

func (r *databaseHostLinkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	m, diags := r.get(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	parent, host := m.ParentUUID.ValueString(), m.DatabaseHostUUID.ValueString()
	linked, err := r.client.LinkedDatabaseHosts(ctx, r.parent, parent)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read database hosts", err.Error())
		return
	}
	for _, u := range linked {
		if u == host {
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *databaseHostLinkResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
	// Every attribute requires replacement.
}

func (r *databaseHostLinkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	m, diags := r.get(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.UnlinkDatabaseHost(ctx, r.parent, m.ParentUUID.ValueString(), m.DatabaseHostUUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to unlink database host", err.Error())
	}
}

// ImportState takes "<location or node UUID>/<database host UUID>".
func (r *databaseHostLinkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parent, host, ok := strings.Cut(req.ID, "/")
	if !ok || !isUUID(parent) || !isUUID(host) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Import the link as <%s UUID>/<database host UUID>.", r.kind))
		return
	}
	resp.Diagnostics.Append(r.set(ctx, &resp.State, parent, host)...)
}
