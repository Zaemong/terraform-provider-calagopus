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
	_ datasource.DataSource              = (*mountDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*mountDataSource)(nil)
)

func newMountDataSource() datasource.DataSource {
	return &mountDataSource{}
}

type mountDataSource struct {
	client *client.Client
}

func (d *mountDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mount"
}

func (d *mountDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Description: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		Description: "Looks up a mount by its exact name.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Exact name of the mount. Names are case-sensitive.",
				Required:    true,
			},
			"id":          computed("UUID of the mount."),
			"description": computed("Description of the mount."),
			"source":      computed("Path on the node that is mounted."),
			"target":      computed("Path inside the server container."),
			"read_only": schema.BoolAttribute{
				Description: "Whether the container sees the mount read-only.",
				Computed:    true,
			},
			"user_mountable": schema.BoolAttribute{
				Description: "Whether server users can attach and detach the mount themselves.",
				Computed:    true,
			},
			"created": computed("Time the mount was created, in RFC 3339 format."),
		},
	}
}

func (d *mountDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = c
}

func (d *mountDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg mountModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	m, err := d.client.FindMountByName(ctx, cfg.Name.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Mount not found", fmt.Sprintf("No mount is named %q.", cfg.Name.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to look up mount", err.Error())
		return
	}

	cfg.fromAPI(m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
