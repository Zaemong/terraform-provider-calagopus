package provider

import (
	"context"
	"fmt"
	"strings"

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
	_ resource.ResourceWithImportState = (*mountLinkResource)(nil)
	_ resource.ResourceWithImportState = (*eggMountResource)(nil)
)

// mountLinkResource is calagopus_node_mount and calagopus_server_mount: one
// mount linked to one node or server.
type mountLinkResource struct {
	client *client.Client
	parent client.MountParent
	kind   string // "node" or "server"
	desc   string
}

func newNodeMountResource() resource.Resource {
	return &mountLinkResource{parent: client.NodeMounts, kind: "node",
		desc: "Allows a mount on a node. A server can use the mount once it is also allowed for the " +
			"server's egg (calagopus_egg_mount) and added to the server (calagopus_server_mount). " +
			"Removing the link does not remove the mount from servers that already use it."}
}

func newServerMountResource() resource.Resource {
	return &mountLinkResource{parent: client.ServerMounts, kind: "server",
		desc: "Adds a mount to a server. The panel accepts it only when the mount is linked to the " +
			"server's node (calagopus_node_mount) and egg (calagopus_egg_mount), so make this resource " +
			"depend on both links. Removing the node or egg link later does not remove the mount from the server."}
}

func (r *mountLinkResource) parentAttr() string { return r.kind + "_uuid" }

func (r *mountLinkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind + "_mount"
}

func (r *mountLinkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: r.desc + " Changing either UUID replaces the link.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   fmt.Sprintf("<%s UUID>/<mount UUID>.", r.kind),
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			r.parentAttr(): schema.StringAttribute{
				Description:   fmt.Sprintf("UUID of the %s.", r.kind),
				Required:      true,
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"mount_uuid": schema.StringAttribute{
				Description:   "UUID of the mount.",
				Required:      true,
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *mountLinkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

type attrGetter interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}

// get and set read the model by hand, since the parent attribute's name
// depends on the resource.
func (r *mountLinkResource) get(ctx context.Context, src attrGetter) (parent, mount string, diags diag.Diagnostics) {
	var p, m types.String
	diags.Append(src.GetAttribute(ctx, path.Root(r.parentAttr()), &p)...)
	diags.Append(src.GetAttribute(ctx, path.Root("mount_uuid"), &m)...)
	return p.ValueString(), m.ValueString(), diags
}

func (r *mountLinkResource) set(ctx context.Context, st *tfsdk.State, parent, mount string) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.Append(st.SetAttribute(ctx, path.Root("id"), parent+"/"+mount)...)
	diags.Append(st.SetAttribute(ctx, path.Root(r.parentAttr()), parent)...)
	diags.Append(st.SetAttribute(ctx, path.Root("mount_uuid"), mount)...)
	return diags
}

func (r *mountLinkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	parent, mount, diags := r.get(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.LinkMount(ctx, r.parent, parent, mount)
	switch {
	case err == nil:
	case client.IsConflict(err):
		resp.Diagnostics.AddError("Mount already linked",
			fmt.Sprintf("The mount is already linked to this %s. Import the link with:\n\n"+
				"  terraform import <address> %s/%s", r.kind, parent, mount))
		return
	case r.parent == client.ServerMounts && client.IsNotFound(err):
		resp.Diagnostics.AddError("Mount not available to the server",
			"The panel adds a mount to a server only when the mount is linked to the server's node "+
				"(calagopus_node_mount) and to its egg (calagopus_egg_mount). Create both links first, "+
				"and make this resource depend on them. The panel also answers this way when the "+
				"server does not exist.\n\n"+err.Error())
		return
	default:
		resp.Diagnostics.AddError("Failed to link mount", err.Error())
		return
	}
	resp.Diagnostics.Append(r.set(ctx, &resp.State, parent, mount)...)
}

func (r *mountLinkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	parent, mount, diags := r.get(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	linked, err := r.client.MountLinked(ctx, r.parent, parent, mount)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read mounts", err.Error())
		return
	}
	if !linked {
		resp.State.RemoveResource(ctx)
	}
}

func (r *mountLinkResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
	// Every attribute requires replacement.
}

func (r *mountLinkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	parent, mount, diags := r.get(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.UnlinkMount(ctx, r.parent, parent, mount)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to unlink mount", err.Error())
	}
}

// ImportState takes "<node or server UUID>/<mount UUID>".
func (r *mountLinkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parent, mount, ok := strings.Cut(req.ID, "/")
	if !ok || !isUUID(parent) || !isUUID(mount) {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Import the link as <%s UUID>/<mount UUID>.", r.kind))
		return
	}
	resp.Diagnostics.Append(r.set(ctx, &resp.State, parent, mount)...)
}

// eggMountResource is calagopus_egg_mount. The panel keys the link by egg and
// mount; the nest UUID is only part of the egg's API path.
type eggMountResource struct {
	client *client.Client
}

type eggMountModel struct {
	ID        types.String `tfsdk:"id"`
	NestUUID  types.String `tfsdk:"nest_uuid"`
	EggUUID   types.String `tfsdk:"egg_uuid"`
	MountUUID types.String `tfsdk:"mount_uuid"`
}

func newEggMountResource() resource.Resource {
	return &eggMountResource{}
}

func (r *eggMountResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_egg_mount"
}

func (r *eggMountResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Allows a mount for an egg. A server can use the mount once it is also allowed on the " +
			"server's node (calagopus_node_mount) and added to the server (calagopus_server_mount). " +
			"Removing the link does not remove the mount from servers that already use it. " +
			"Changing egg_uuid or mount_uuid replaces the link.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "<egg UUID>/<mount UUID>.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"nest_uuid": schema.StringAttribute{
				Description: "UUID of the egg's nest. The panel needs it to reach the egg. When the egg " +
					"moves to another nest the link stays, and Terraform reads the new nest UUID.",
				Required:   true,
				Validators: []validator.String{uuidValidator()},
			},
			"egg_uuid": schema.StringAttribute{
				Description:   "UUID of the egg.",
				Required:      true,
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"mount_uuid": schema.StringAttribute{
				Description:   "UUID of the mount.",
				Required:      true,
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *eggMountResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func (r *eggMountResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan eggMountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	egg, mount := plan.EggUUID.ValueString(), plan.MountUUID.ValueString()
	err := r.client.LinkEggMount(ctx, plan.NestUUID.ValueString(), egg, mount)
	if client.IsConflict(err) {
		resp.Diagnostics.AddError("Mount already linked",
			fmt.Sprintf("The mount is already linked to this egg. Import the link with:\n\n"+
				"  terraform import <address> %s/%s", egg, mount))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to link mount to egg", err.Error())
		return
	}
	plan.ID = types.StringValue(egg + "/" + mount)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *eggMountResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state eggMountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	nest, err := r.client.MountEggNest(ctx, state.MountUUID.ValueString(), state.EggUUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read egg mounts", err.Error())
		return
	}
	if nest == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	state.NestUUID = types.StringValue(nest)
	state.ID = types.StringValue(state.EggUUID.ValueString() + "/" + state.MountUUID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update only records a new nest_uuid: the link itself does not change.
func (r *eggMountResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan eggMountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *eggMountResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state eggMountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.UnlinkEggMount(ctx, state.NestUUID.ValueString(), state.EggUUID.ValueString(), state.MountUUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to unlink mount from egg", err.Error())
	}
}

// ImportState takes "<egg UUID>/<mount UUID>". Read finds the nest.
func (r *eggMountResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	egg, mount, ok := strings.Cut(req.ID, "/")
	if !ok || !isUUID(egg) || !isUUID(mount) {
		resp.Diagnostics.AddError("Invalid import ID", "Import the link as <egg UUID>/<mount UUID>.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("egg_uuid"), egg)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("mount_uuid"), mount)...)
}
