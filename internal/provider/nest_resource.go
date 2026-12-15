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
	_ resource.Resource                = (*nestResource)(nil)
	_ resource.ResourceWithConfigure   = (*nestResource)(nil)
	_ resource.ResourceWithImportState = (*nestResource)(nil)
)

func newNestResource() resource.Resource {
	return &nestResource{}
}

type nestResource struct {
	client *client.Client
}

type nestModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Author      types.String `tfsdk:"author"`
	Description types.String `tfsdk:"description"`
	Created     types.String `tfsdk:"created"`
}

func (m *nestModel) fromAPI(n *client.Nest) {
	m.ID = types.StringValue(n.UUID)
	m.Name = types.StringValue(n.Name)
	m.Author = types.StringValue(n.Author)
	m.Description = types.StringPointerValue(n.Description)
	m.Created = formatTime(n.Created)
}

func (r *nestResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_nest"
}

func (r *nestResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A nest groups eggs. Names are unique in the panel. " +
			"Terraform does not delete eggs: destroying a nest fails while it has eggs.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the nest, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name of the nest. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"author": schema.StringAttribute{
				Description: "Author of the nest, usually an email address.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(2, 255)},
			},
			"description": schema.StringAttribute{
				Description: "Description of the nest.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"created": schema.StringAttribute{
				Description:   "Time the nest was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *nestResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func (r *nestResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan nestModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	n, err := r.client.CreateNest(ctx, client.CreateNestRequest{
		Name:        plan.Name.ValueString(),
		Author:      plan.Author.ValueString(),
		Description: stringPtr(plan.Description),
	})
	if client.IsConflict(err) {
		summary, detail := existsError("nest", plan.Name.ValueString(), err)
		resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create nest", err.Error())
		return
	}

	plan.fromAPI(n)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *nestResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state nestModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	n, err := r.client.GetNest(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read nest", err.Error())
		return
	}

	state.fromAPI(n)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *nestResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state nestModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	err := r.client.UpdateNest(ctx, id, client.UpdateNestRequest{
		Name:        plan.Name.ValueStringPointer(),
		Author:      plan.Author.ValueStringPointer(),
		Description: client.FromPtr(stringPtr(plan.Description)),
	})
	if client.IsConflict(err) {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Nest name already in use",
			fmt.Sprintf("Another nest is named %q.\n\n%s", plan.Name.ValueString(), err))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to update nest", err.Error())
		return
	}

	n, err := r.client.GetNest(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read nest after update", err.Error())
		return
	}
	plan.fromAPI(n)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *nestResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state nestModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Never ask the panel to delete eggs: they are not managed by Terraform.
	err := r.client.DeleteNest(ctx, state.ID.ValueString(), false)
	switch {
	case err == nil, client.IsNotFound(err):
	case client.IsConflict(err):
		resp.Diagnostics.AddError("Nest still has eggs",
			"The provider does not delete eggs. Delete the nest's eggs in the panel first.\n\n"+err.Error())
	default:
		resp.Diagnostics.AddError("Failed to delete nest", err.Error())
	}
}

// ImportState accepts a UUID or a nest name.
func (r *nestResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "nest", r.client.FindNestByName,
		func(n *client.Nest) string { return n.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
