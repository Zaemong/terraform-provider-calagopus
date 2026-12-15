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
	_ datasource.DataSource              = (*nodeDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*nodeDataSource)(nil)
)

func newNodeDataSource() datasource.DataSource {
	return &nodeDataSource{}
}

type nodeDataSource struct {
	client *client.Client
}

func (d *nodeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node"
}

func (d *nodeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Description: desc, Computed: true}
	}
	num := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{Description: desc, Computed: true}
	}
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Description: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		Description: "Looks up a node by its exact name. The panel does not return the node token.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Exact name of the node. Names are case-sensitive.",
				Required:    true,
			},
			"id":                        str("UUID of the node."),
			"location_uuid":             str("UUID of the location the node belongs to."),
			"backup_configuration_uuid": str("UUID of the backup configuration for the node's servers."),
			"description":               str("Description of the node."),
			"url": schema.StringAttribute{
				Description: "URL the panel uses to reach Wings.", Computed: true, CustomType: urlType{},
			},
			"public_url": schema.StringAttribute{
				Description: "URL browsers use to reach Wings, if it differs from url.", Computed: true, CustomType: urlType{},
			},
			"wings_proxy":         flag("Whether public_url is the panel's Wings proxy for this node."),
			"sftp_host":           str("Host name shown to users for SFTP."),
			"sftp_port":           num("Port of the Wings SFTP server."),
			"memory":              num("Memory, in MiB, that servers on the node may use in total."),
			"disk":                num("Disk space, in MiB, that servers on the node may use in total."),
			"deployment_enabled":  flag("Whether new servers can be placed on the node automatically."),
			"maintenance_enabled": flag("Whether the node is in maintenance mode."),
			"created":             str("Time the node was created, in RFC 3339 format."),
		},
	}
}

func (d *nodeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = c
}

func (d *nodeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg nodeModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	n, err := d.client.FindNodeByName(ctx, cfg.Name.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Node not found",
			fmt.Sprintf("No node is named %q.", cfg.Name.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to look up node", err.Error())
		return
	}

	cfg.fromAPI(n, func(uuid string) string { return nodeProxyURL(d.client, uuid) })
	// Unlike the resource, show public_url even when it is the Wings proxy.
	cfg.PublicURL = urlPointer(n.PublicURL)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
