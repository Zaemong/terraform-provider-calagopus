package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ datasource.DataSource              = (*roleDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*roleDataSource)(nil)
)

func newRoleDataSource() datasource.DataSource {
	return &roleDataSource{}
}

type roleDataSource struct {
	client *client.Client
}

func (d *roleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (d *roleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up a role by its exact name.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Exact name of the role. Names are case-sensitive.",
				Required:    true,
			},
			"id":                 schema.StringAttribute{Description: "UUID of the role.", Computed: true},
			"description":        schema.StringAttribute{Description: "Description of the role.", Computed: true},
			"require_two_factor": schema.BoolAttribute{Description: "Whether users with this role must set up two-factor authentication.", Computed: true},
			"admin_permissions": schema.SetAttribute{
				Description: "Admin permissions.", ElementType: types.StringType, Computed: true,
			},
			"server_permissions": schema.SetAttribute{
				Description: "Permissions on every server.", ElementType: types.StringType, Computed: true,
			},
			"created": schema.StringAttribute{Description: "Time the role was created, in RFC 3339 format.", Computed: true},
		},
	}
}

func (d *roleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = c
}

func (d *roleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg roleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	role, err := d.client.FindRoleByName(ctx, cfg.Name.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Role not found", fmt.Sprintf("No role is named %q.", cfg.Name.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to look up role", err.Error())
		return
	}

	resp.Diagnostics.Append(cfg.fromAPI(ctx, role)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
