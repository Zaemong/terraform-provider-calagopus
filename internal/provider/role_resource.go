package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                = (*roleResource)(nil)
	_ resource.ResourceWithConfigure   = (*roleResource)(nil)
	_ resource.ResourceWithImportState = (*roleResource)(nil)
)

func newRoleResource() resource.Resource {
	return &roleResource{}
}

type roleResource struct {
	client *client.Client
}

type roleModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
	RequireTwoFactor  types.Bool   `tfsdk:"require_two_factor"`
	AdminPermissions  types.Set    `tfsdk:"admin_permissions"`
	ServerPermissions types.Set    `tfsdk:"server_permissions"`
	Created           types.String `tfsdk:"created"`
}

func (m *roleModel) fromAPI(ctx context.Context, r *client.Role) diag.Diagnostics {
	var diags, d diag.Diagnostics
	m.ID = types.StringValue(r.UUID)
	m.Name = types.StringValue(r.Name)
	m.Description = types.StringPointerValue(r.Description)
	m.RequireTwoFactor = types.BoolValue(r.RequireTwoFactor)
	m.AdminPermissions, d = types.SetValueFrom(ctx, types.StringType, nonNil(r.AdminPermissions))
	diags.Append(d...)
	m.ServerPermissions, d = types.SetValueFrom(ctx, types.StringType, nonNil(r.ServerPermissions))
	diags.Append(d...)
	m.Created = formatTime(r.Created)
	return diags
}

// permissions returns the plan's permission sets as non-nil slices, so an empty
// set is sent as [] and removes every permission.
func (m *roleModel) permissions(ctx context.Context) (admin, server []string, diags diag.Diagnostics) {
	admin, server = []string{}, []string{}
	diags.Append(m.AdminPermissions.ElementsAs(ctx, &admin, false)...)
	diags.Append(m.ServerPermissions.ElementsAs(ctx, &server, false)...)
	return admin, server, diags
}

// grantHint explains the panel's "more permissions than self" error.
func grantHint(err error) string {
	return "The panel only lets an API key put permissions into a role that the key holds itself, " +
		"both admin and server permissions. Give the API key every permission the role lists, " +
		"or check the key's permissions for roles.create and roles.update.\n\n" + err.Error()
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (r *roleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (r *roleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	emptySet := types.SetValueMust(types.StringType, nil)
	resp.Schema = schema.Schema{
		Description: "A role gives users admin permissions and permissions on every server. Names are unique in the panel.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the role, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name of the role. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				Description: "Description of the role.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"require_two_factor": schema.BoolAttribute{
				Description: "Whether users with this role must set up two-factor authentication. Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"admin_permissions": schema.SetAttribute{
				Description: "Admin permissions, such as locations.read. The panel rejects unknown names. Defaults to none.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(emptySet),
			},
			"server_permissions": schema.SetAttribute{
				Description: "Permissions on every server, such as control.console. The panel rejects unknown names. Defaults to none.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(emptySet),
			},
			"created": schema.StringAttribute{
				Description:   "Time the role was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *roleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	admin, server, diags := plan.permissions(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	role, err := r.client.CreateRole(ctx, client.CreateRoleRequest{
		Name:              plan.Name.ValueString(),
		Description:       stringPtr(plan.Description),
		RequireTwoFactor:  plan.RequireTwoFactor.ValueBool(),
		AdminPermissions:  admin,
		ServerPermissions: server,
	})
	if client.IsConflict(err) {
		summary, detail := existsError("role", plan.Name.ValueString(), err)
		resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
		return
	}
	if client.IsForbidden(err) {
		resp.Diagnostics.AddError("Failed to create role", grantHint(err))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create role", err.Error())
		return
	}

	resp.Diagnostics.Append(plan.fromAPI(ctx, role)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	role, err := r.client.GetRole(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read role", err.Error())
		return
	}

	resp.Diagnostics.Append(state.fromAPI(ctx, role)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	admin, server, diags := plan.permissions(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	err := r.client.UpdateRole(ctx, id, client.UpdateRoleRequest{
		Name:              plan.Name.ValueStringPointer(),
		Description:       client.FromPtr(stringPtr(plan.Description)),
		RequireTwoFactor:  plan.RequireTwoFactor.ValueBoolPointer(),
		AdminPermissions:  admin,
		ServerPermissions: server,
	})
	if client.IsConflict(err) {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Role name already in use",
			fmt.Sprintf("Another role is named %q.\n\n%s", plan.Name.ValueString(), err))
		return
	}
	if client.IsForbidden(err) {
		resp.Diagnostics.AddError("Failed to update role", grantHint(err))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to update role", err.Error())
		return
	}

	role, err := r.client.GetRole(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read role after update", err.Error())
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, role)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteRole(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete role", err.Error())
	}
}

// ImportState accepts a UUID or a role name.
func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "role", r.client.FindRoleByName,
		func(role *client.Role) string { return role.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
