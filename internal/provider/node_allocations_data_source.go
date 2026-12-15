package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var _ datasource.DataSourceWithConfigure = (*nodeAllocationsDataSource)(nil)

func newNodeAllocationsDataSource() datasource.DataSource {
	return &nodeAllocationsDataSource{}
}

type nodeAllocationsDataSource struct {
	client *client.Client
}

type nodeAllocationsDataModel struct {
	NodeUUID    types.String `tfsdk:"node_uuid"`
	IP          types.String `tfsdk:"ip"`
	Allocations types.List   `tfsdk:"allocations"`
}

var allocationObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":          types.StringType,
	"ip":          types.StringType,
	"ip_alias":    types.StringType,
	"port":        types.Int64Type,
	"server_uuid": types.StringType,
}}

func (d *nodeAllocationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node_allocations"
}

func (d *nodeAllocationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the allocations of a node, such as ones made in the panel.",
		Attributes: map[string]schema.Attribute{
			"node_uuid": schema.StringAttribute{
				Description: "UUID of the node.",
				Required:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"ip": schema.StringAttribute{
				Description: "Only list the allocations on this IP.",
				Optional:    true,
				Validators:  []validator.String{ipValidator{}},
			},
			"allocations": schema.ListNestedAttribute{
				Description: "The allocations, sorted by IP and port.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":          schema.StringAttribute{Description: "UUID of the allocation.", Computed: true},
					"ip":          schema.StringAttribute{Description: "IP address.", Computed: true},
					"ip_alias":    schema.StringAttribute{Description: "Address shown to users in place of ip.", Computed: true},
					"port":        schema.Int64Attribute{Description: "Port.", Computed: true},
					"server_uuid": schema.StringAttribute{Description: "UUID of the server that uses the allocation, if any.", Computed: true},
				}},
			},
		},
	}
}

func (d *nodeAllocationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = c
}

func (d *nodeAllocationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data nodeAllocationsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	allocs, err := d.client.ListAllocations(ctx, data.NodeUUID.ValueString(), data.IP.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to list allocations", err.Error())
		return
	}
	slices.SortFunc(allocs, func(a, b client.Allocation) int {
		if c := strings.Compare(a.IP, b.IP); c != 0 {
			return c
		}
		return int(a.Port - b.Port)
	})
	items := make([]attr.Value, 0, len(allocs))
	for _, a := range allocs {
		obj, diags := types.ObjectValue(allocationObjectType.AttrTypes, map[string]attr.Value{
			"id":          types.StringValue(a.UUID),
			"ip":          types.StringValue(a.IP),
			"ip_alias":    types.StringPointerValue(a.IPAlias),
			"port":        types.Int64Value(a.Port),
			"server_uuid": types.StringPointerValue(a.ServerUUID()),
		})
		resp.Diagnostics.Append(diags...)
		items = append(items, obj)
	}
	list, diags := types.ListValue(allocationObjectType, items)
	resp.Diagnostics.Append(diags...)
	data.Allocations = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
