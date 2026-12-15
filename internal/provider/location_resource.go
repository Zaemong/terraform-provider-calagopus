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
	_ resource.Resource                = (*locationResource)(nil)
	_ resource.ResourceWithConfigure   = (*locationResource)(nil)
	_ resource.ResourceWithImportState = (*locationResource)(nil)
)

func newLocationResource() resource.Resource {
	return &locationResource{}
}

type locationResource struct {
	client *client.Client
}

type locationModel struct {
	ID                      types.String `tfsdk:"id"`
	Name                    types.String `tfsdk:"name"`
	Description             types.String `tfsdk:"description"`
	Flag                    types.String `tfsdk:"flag"`
	BackupConfigurationUUID types.String `tfsdk:"backup_configuration_uuid"`
	Created                 types.String `tfsdk:"created"`
}

func (m *locationModel) fromAPI(l *client.Location) {
	m.ID = types.StringValue(l.UUID)
	m.Name = types.StringValue(l.Name)
	m.Description = types.StringPointerValue(l.Description)
	m.Flag = types.StringPointerValue(l.Flag)
	m.BackupConfigurationUUID = types.StringPointerValue(l.BackupConfigurationUUID())
	m.Created = formatTime(l.Created)
}

func (r *locationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_location"
}

func (r *locationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A location groups nodes. Names are unique in the panel.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the location, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name of the location. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				Description: "Description of the location.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"flag": schema.StringAttribute{
				Description: "Two-letter flag code shown next to the location.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(2, 2)},
			},
			"backup_configuration_uuid": schema.StringAttribute{
				Description: "UUID of the backup configuration used by the location's nodes.",
				Optional:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"created": schema.StringAttribute{
				Description:   "Time the location was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *locationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func (r *locationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan locationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	l, err := r.client.CreateLocation(ctx, client.CreateLocationRequest{
		Name:                    plan.Name.ValueString(),
		Description:             stringPtr(plan.Description),
		Flag:                    stringPtr(plan.Flag),
		BackupConfigurationUUID: stringPtr(plan.BackupConfigurationUUID),
	})
	if client.IsConflict(err) {
		summary, detail := existsError("location", plan.Name.ValueString(), err)
		resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create location", err.Error())
		return
	}

	plan.fromAPI(l)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *locationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state locationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	l, err := r.client.GetLocation(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		// Deleted outside Terraform. Dropping it from state makes Terraform plan to create it again.
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read location", err.Error())
		return
	}

	state.fromAPI(l)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *locationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state locationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Send every attribute. A null in the plan clears the field in the panel.
	id := state.ID.ValueString()
	err := r.client.UpdateLocation(ctx, id, client.UpdateLocationRequest{
		Name:                    client.Value(plan.Name.ValueString()),
		Description:             client.FromPtr(stringPtr(plan.Description)),
		Flag:                    client.FromPtr(stringPtr(plan.Flag)),
		BackupConfigurationUUID: client.FromPtr(stringPtr(plan.BackupConfigurationUUID)),
	})
	if client.IsConflict(err) {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Location name already in use",
			fmt.Sprintf("Another location is named %q.\n\n%s", plan.Name.ValueString(), err))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to update location", err.Error())
		return
	}

	// PATCH returns an empty body, so read the location back.
	l, err := r.client.GetLocation(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read location after update", err.Error())
		return
	}
	plan.fromAPI(l)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *locationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state locationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteLocation(ctx, state.ID.ValueString())
	switch {
	case err == nil, client.IsNotFound(err):
	case client.IsConflict(err):
		resp.Diagnostics.AddError("Location still has nodes",
			"The panel does not delete a location while nodes are in it. "+
				"Move or delete the nodes first.\n\n"+err.Error())
	default:
		resp.Diagnostics.AddError("Failed to delete location", err.Error())
	}
}

// ImportState accepts a UUID or a location name.
func (r *locationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "location", r.client.FindLocationByName,
		func(l *client.Location) string { return l.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
