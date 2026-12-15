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

var _ datasource.DataSourceWithConfigure = (*userDataSource)(nil)

func newUserDataSource() datasource.DataSource {
	return &userDataSource{}
}

type userDataSource struct {
	client *client.Client
}

type userDataModel struct {
	ID          types.String `tfsdk:"id"`
	Username    types.String `tfsdk:"username"`
	Email       types.String `tfsdk:"email"`
	NameFirst   types.String `tfsdk:"name_first"`
	NameLast    types.String `tfsdk:"name_last"`
	ExternalID  types.String `tfsdk:"external_id"`
	RoleUUID    types.String `tfsdk:"role_uuid"`
	Admin       types.Bool   `tfsdk:"admin"`
	Frozen      types.Bool   `tfsdk:"frozen"`
	Suspended   types.Bool   `tfsdk:"suspended"`
	Language    types.String `tfsdk:"language"`
	TOTPEnabled types.Bool   `tfsdk:"totp_enabled"`
	Created     types.String `tfsdk:"created"`
}

func (d *userDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (d *userDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Description: desc, Computed: true}
	}
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Description: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		Description: "Looks up a user by their exact username.",
		Attributes: map[string]schema.Attribute{
			"username": schema.StringAttribute{
				Description: "Exact username of the user.",
				Required:    true,
			},
			"id":           str("UUID of the user."),
			"email":        str("Email address."),
			"name_first":   str("First name."),
			"name_last":    str("Last name."),
			"external_id":  str("ID of the user in another system."),
			"role_uuid":    str("UUID of the user's role."),
			"admin":        flag("Whether the user is an administrator."),
			"frozen":       flag("Whether the user is frozen."),
			"suspended":    flag("Whether the user is suspended."),
			"language":     str("Language of the panel for the user."),
			"totp_enabled": flag("Whether the user has set up two-factor authentication."),
			"created":      str("Time the user was created, in RFC 3339 format."),
		},
	}
}

func (d *userDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = c
}

func (d *userDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg userDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, err := d.client.FindUserByUsername(ctx, cfg.Username.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("User not found",
			fmt.Sprintf("No user has the username %q.", cfg.Username.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to look up user", err.Error())
		return
	}
	var m userModel
	m.fromAPI(u)
	resp.Diagnostics.Append(resp.State.Set(ctx, &userDataModel{
		ID: m.ID, Username: m.Username, Email: m.Email, NameFirst: m.NameFirst, NameLast: m.NameLast,
		ExternalID: m.ExternalID, RoleUUID: m.RoleUUID, Admin: m.Admin, Frozen: m.Frozen,
		Suspended: m.Suspended, Language: m.Language, TOTPEnabled: m.TOTPEnabled, Created: m.Created,
	})...)
}
