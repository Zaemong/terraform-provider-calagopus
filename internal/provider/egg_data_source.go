package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var _ datasource.DataSourceWithConfigure = (*eggDataSource)(nil)

func newEggDataSource() datasource.DataSource {
	return &eggDataSource{}
}

type eggDataSource struct {
	client *client.Client
}

type eggDataModel struct {
	ID              types.String `tfsdk:"id"`
	NestUUID        types.String `tfsdk:"nest_uuid"`
	Name            types.String `tfsdk:"name"`
	Author          types.String `tfsdk:"author"`
	Description     types.String `tfsdk:"description"`
	DockerImages    types.Map    `tfsdk:"docker_images"`
	StartupCommands types.Map    `tfsdk:"startup_commands"`
	Variables       types.List   `tfsdk:"variables"`
}

func (d *eggDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_egg"
}

func (d *eggDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Description: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		Description: "Looks up an egg by its exact name in a nest.",
		Attributes: map[string]schema.Attribute{
			"nest_uuid": schema.StringAttribute{
				Description: "UUID of the nest.",
				Required:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"name": schema.StringAttribute{
				Description: "Exact name of the egg.",
				Required:    true,
			},
			"id":          str("UUID of the egg."),
			"author":      str("Author of the egg."),
			"description": str("Description of the egg."),
			"docker_images": schema.MapAttribute{
				Description: "Docker images servers can use, keyed by display name.",
				Computed:    true, ElementType: types.StringType,
			},
			"startup_commands": schema.MapAttribute{
				Description: "Startup commands, keyed by display name.",
				Computed:    true, ElementType: types.StringType,
			},
			"variables": schema.ListAttribute{
				Description: "Variables of the egg, with the same fields as in calagopus_egg.",
				Computed:    true,
				ElementType: eggVariableType,
			},
		},
	}
}

func (d *eggDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = c
}

func (d *eggDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data eggDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	nest, name := data.NestUUID.ValueString(), data.Name.ValueString()
	egg, err := d.client.FindEggByName(ctx, nest, name)
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Egg not found", fmt.Sprintf("The nest has no egg named %q.", name))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to look up egg", err.Error())
		return
	}
	exported, err := d.client.ExportEgg(ctx, nest, egg.UUID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read egg", err.Error())
		return
	}
	data.ID = types.StringValue(egg.UUID)
	data.Author = types.StringValue(egg.Author)
	data.Description = types.StringPointerValue(egg.Description)
	var diags diag.Diagnostics
	data.DockerImages, diags = types.MapValueFrom(ctx, types.StringType, nonNilMap(egg.DockerImages))
	resp.Diagnostics.Append(diags...)
	data.StartupCommands, diags = types.MapValueFrom(ctx, types.StringType, nonNilMap(egg.StartupCommands))
	resp.Diagnostics.Append(diags...)
	if data.Variables, err = exportedVariables(exported); err != nil {
		resp.Diagnostics.AddError("Failed to read egg variables", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
