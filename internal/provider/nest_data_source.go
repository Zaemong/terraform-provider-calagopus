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
	_ datasource.DataSource              = (*nestDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*nestDataSource)(nil)
)

func newNestDataSource() datasource.DataSource {
	return &nestDataSource{}
}

type nestDataSource struct {
	client *client.Client
}

func (d *nestDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_nest"
}

func (d *nestDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up a nest by its exact name.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Exact name of the nest. Names are case-sensitive.",
				Required:    true,
			},
			"id":          schema.StringAttribute{Description: "UUID of the nest.", Computed: true},
			"author":      schema.StringAttribute{Description: "Author of the nest.", Computed: true},
			"description": schema.StringAttribute{Description: "Description of the nest.", Computed: true},
			"created":     schema.StringAttribute{Description: "Time the nest was created, in RFC 3339 format.", Computed: true},
		},
	}
}

func (d *nestDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = c
}

func (d *nestDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg nestModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	n, err := d.client.FindNestByName(ctx, cfg.Name.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Nest not found", fmt.Sprintf("No nest is named %q.", cfg.Name.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to look up nest", err.Error())
		return
	}

	cfg.fromAPI(n)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
