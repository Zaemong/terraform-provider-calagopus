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
	_ datasource.DataSource              = (*eggRepositoryDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*eggRepositoryDataSource)(nil)
)

func newEggRepositoryDataSource() datasource.DataSource {
	return &eggRepositoryDataSource{}
}

type eggRepositoryDataSource struct {
	client *client.Client
}

type eggRepositoryDataModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	GitRepository       types.String `tfsdk:"git_repository"`
	CredentialsType     types.String `tfsdk:"credentials_type"`
	CredentialsUsername types.String `tfsdk:"credentials_username"`
	SSHHostKey          types.String `tfsdk:"ssh_host_key"`
	DefaultNestUUID     types.String `tfsdk:"default_nest_uuid"`
	AutoSync            types.Bool   `tfsdk:"auto_sync"`
	LastSynced          types.String `tfsdk:"last_synced"`
	Created             types.String `tfsdk:"created"`
}

func (d *eggRepositoryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_egg_repository"
}

func (d *eggRepositoryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Description: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		Description: "Looks up an egg repository by its exact name. The panel does not return secrets.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Exact name of the egg repository. Names are case-sensitive.",
				Required:    true,
			},
			"id":                   str("UUID of the egg repository."),
			"description":          str("Description of the egg repository."),
			"git_repository":       str("URL of the Git repository."),
			"credentials_type":     str("none, password or private_key."),
			"credentials_username": str("User name for the Git server. Null when credentials_type is none."),
			"ssh_host_key":         str("Public host key of the SSH server."),
			"default_nest_uuid":    str("UUID of the default nest."),
			"auto_sync":            schema.BoolAttribute{Description: "Whether the panel syncs the repository every day.", Computed: true},
			"last_synced":          str("Time of the last sync, in RFC 3339 format. Null if never synced."),
			"created":              str("Time the egg repository was created, in RFC 3339 format."),
		},
	}
}

func (d *eggRepositoryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = c
}

func (d *eggRepositoryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg eggRepositoryDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r, err := d.client.FindEggRepositoryByName(ctx, cfg.Name.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Egg repository not found",
			fmt.Sprintf("No egg repository is named %q.", cfg.Name.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to look up egg repository", err.Error())
		return
	}

	cfg.ID = types.StringValue(r.UUID)
	cfg.Description = types.StringPointerValue(r.Description)
	cfg.GitRepository = types.StringValue(r.GitRepository)
	cfg.CredentialsType = types.StringValue(r.Credentials.Type)
	cfg.CredentialsUsername = types.StringNull()
	if r.Credentials.Username != "" {
		cfg.CredentialsUsername = types.StringValue(r.Credentials.Username)
	}
	cfg.SSHHostKey = types.StringPointerValue(r.SSHHostKey)
	cfg.DefaultNestUUID = types.StringPointerValue(r.DefaultNestUUID())
	cfg.AutoSync = types.BoolValue(r.AutoSync)
	cfg.LastSynced = types.StringNull()
	if r.LastSynced != nil {
		cfg.LastSynced = formatTime(*r.LastSynced)
	}
	cfg.Created = formatTime(r.Created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
