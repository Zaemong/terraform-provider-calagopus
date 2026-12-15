package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                = (*mountResource)(nil)
	_ resource.ResourceWithConfigure   = (*mountResource)(nil)
	_ resource.ResourceWithImportState = (*mountResource)(nil)
)

func newMountResource() resource.Resource {
	return &mountResource{}
}

type mountResource struct {
	client *client.Client
}

type mountModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Source        types.String `tfsdk:"source"`
	Target        types.String `tfsdk:"target"`
	ReadOnly      types.Bool   `tfsdk:"read_only"`
	UserMountable types.Bool   `tfsdk:"user_mountable"`
	Created       types.String `tfsdk:"created"`
}

func (m *mountModel) fromAPI(v *client.Mount) {
	m.ID = types.StringValue(v.UUID)
	m.Name = types.StringValue(v.Name)
	m.Description = types.StringPointerValue(v.Description)
	m.Source = types.StringValue(v.Source)
	m.Target = types.StringValue(v.Target)
	m.ReadOnly = types.BoolValue(v.ReadOnly)
	m.UserMountable = types.BoolValue(v.UserMountable)
	m.Created = formatTime(v.Created)
}

func (r *mountResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mount"
}

func (r *mountResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A mount is a directory on the node that Wings bind-mounts into server containers. " +
			"A server can use a mount once the mount is linked to the server's node (calagopus_node_mount) " +
			"and egg (calagopus_egg_mount); calagopus_server_mount then adds it to the server. " +
			"Names are unique, and so is each pair of source and target. Deleting a mount also removes " +
			"its links to eggs, nodes and servers; the panel does not refuse while servers use it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the mount, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name of the mount. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				Description: "Description of the mount.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"source": schema.StringAttribute{
				Description: "Path on the node to mount, such as /srv/shared. Wings mounts it only if the " +
					"node's Wings configuration allows the path.",
				Required:   true,
				Validators: []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"target": schema.StringAttribute{
				Description: "Path inside the server container, such as /mnt/shared.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"read_only": boolDefault("Whether the container sees the mount read-only. Default: false.", false),
			"user_mountable": boolDefault("Whether server users can attach and detach the mount themselves "+
				"on servers whose node and egg allow it. Default: false.", false),
			"created": schema.StringAttribute{
				Description:   "Time the mount was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *mountResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

// mountConflictDetail explains a 409: the panel does not say whether the name
// or the source and target clash.
func mountConflictDetail(m *mountModel, err error) string {
	return fmt.Sprintf("Another mount is named %q, or mounts %q at %q. Names and pairs of source and "+
		"target are unique. To manage an existing mount with Terraform, import it:\n\n"+
		"  terraform import <address> %q\n\n%s",
		m.Name.ValueString(), m.Source.ValueString(), m.Target.ValueString(), m.Name.ValueString(), err)
}

func (r *mountResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan mountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	m, err := r.client.CreateMount(ctx, client.CreateMountRequest{
		Name:          plan.Name.ValueString(),
		Description:   stringPtr(plan.Description),
		Source:        plan.Source.ValueString(),
		Target:        plan.Target.ValueString(),
		ReadOnly:      plan.ReadOnly.ValueBool(),
		UserMountable: plan.UserMountable.ValueBool(),
	})
	if client.IsConflict(err) {
		resp.Diagnostics.AddError("Mount already exists", mountConflictDetail(&plan, err))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create mount", err.Error())
		return
	}

	plan.fromAPI(m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mountResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state mountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	m, err := r.client.GetMount(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read mount", err.Error())
		return
	}

	state.fromAPI(m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *mountResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state mountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Send every attribute. A null description clears it in the panel.
	id := state.ID.ValueString()
	err := r.client.UpdateMount(ctx, id, client.UpdateMountRequest{
		Name:          client.Value(plan.Name.ValueString()),
		Description:   client.FromPtr(stringPtr(plan.Description)),
		Source:        client.Value(plan.Source.ValueString()),
		Target:        client.Value(plan.Target.ValueString()),
		ReadOnly:      client.Value(plan.ReadOnly.ValueBool()),
		UserMountable: client.Value(plan.UserMountable.ValueBool()),
	})
	if client.IsConflict(err) {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Mount name or paths already in use",
			mountConflictDetail(&plan, err))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to update mount", err.Error())
		return
	}

	m, err := r.client.GetMount(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read mount after update", err.Error())
		return
	}
	plan.fromAPI(m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mountResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state mountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteMount(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete mount", err.Error())
	}
}

// ImportState accepts a UUID or a mount name.
func (r *mountResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "mount", r.client.FindMountByName,
		func(m *client.Mount) string { return m.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
