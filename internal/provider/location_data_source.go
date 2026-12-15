package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ datasource.DataSource              = (*locationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*locationDataSource)(nil)
)

func newLocationDataSource() datasource.DataSource {
	return &locationDataSource{}
}

type locationDataSource struct {
	client *client.Client
}

func (d *locationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_location"
}

func (d *locationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up a location by its exact name.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Exact name of the location. Names are case-sensitive.",
				Required:    true,
			},
			"id": schema.StringAttribute{
				Description: "UUID of the location.",
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the location.",
				Computed:    true,
			},
			"flag": schema.StringAttribute{
				Description: "Two-letter flag code shown next to the location.",
				Computed:    true,
			},
			"backup_configuration_uuid": schema.StringAttribute{
				Description: "UUID of the backup configuration used by the location's nodes.",
				Computed:    true,
			},
			"created": schema.StringAttribute{
				Description: "Time the location was created, in RFC 3339 format.",
				Computed:    true,
			},
		},
	}
}

func (d *locationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = c
}

func (d *locationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg locationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	l, err := d.client.FindLocationByName(ctx, cfg.Name.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Location not found",
			fmt.Sprintf("No location is named %q.", cfg.Name.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to look up location", err.Error())
		return
	}

	cfg.fromAPI(l)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
