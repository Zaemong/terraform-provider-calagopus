// Package provider implements the Calagopus Terraform provider.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

const (
	envURL        = "CALAGOPUS_URL"
	envAPIKey     = "CALAGOPUS_API_KEY"
	envUsername   = "CALAGOPUS_USERNAME"
	envPassword   = "CALAGOPUS_PASSWORD"
	envTOTPSecret = "CALAGOPUS_TOTP_SECRET"
)

var (
	_ provider.Provider                       = (*calagopusProvider)(nil)
	_ provider.ProviderWithEphemeralResources = (*calagopusProvider)(nil)
)

type calagopusProvider struct {
	version string
}

type providerModel struct {
	URL        types.String `tfsdk:"url"`
	APIKey     types.String `tfsdk:"api_key"`
	Username   types.String `tfsdk:"username"`
	Password   types.String `tfsdk:"password"`
	TOTPSecret types.String `tfsdk:"totp_secret"`
}

// New returns a constructor for the provider.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &calagopusProvider{version: version}
	}
}

func (p *calagopusProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "calagopus"
	resp.Version = p.version
}

func (p *calagopusProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the admin settings and resources of a Calagopus panel through its HTTP API.",
		Attributes: map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Description: "Base URL of the panel, such as https://panel.example.com. " +
					"Can also be set with the " + envURL + " environment variable.",
				Optional: true,
			},
			"api_key": schema.StringAttribute{
				Description: "API key with the admin permissions the managed resources need. " +
					"Every resource except calagopus_session_settings uses it. " +
					"Can also be set with the " + envAPIKey + " environment variable.",
				Optional:  true,
				Sensitive: true,
			},
			"username": schema.StringAttribute{
				Description: "Username or email address of an administrator, for the changes the panel allows only to an " +
					"administrator session, such as calagopus_session_settings. Use a user that only Terraform logs in as. " +
					"Can also be set with the " + envUsername + " environment variable.",
				Optional: true,
			},
			"password": schema.StringAttribute{
				Description: "Password of that user. Can also be set with the " + envPassword + " environment variable.",
				Optional:    true,
				Sensitive:   true,
			},
			"totp_secret": schema.StringAttribute{
				Description: "Base32 TOTP secret of that user, needed when the user has two-factor authentication. " +
					"The provider computes the codes from it. Can also be set with the " + envTOTPSecret + " environment variable.",
				Optional:  true,
				Sensitive: true,
			},
		},
	}
}

func (p *calagopusProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if cfg.URL.IsUnknown() || cfg.APIKey.IsUnknown() || cfg.Username.IsUnknown() ||
		cfg.Password.IsUnknown() || cfg.TOTPSecret.IsUnknown() {
		// Values come from resources that are not created yet. Terraform calls
		// Configure again once they are known; until then, no client is set.
		return
	}

	url := valueOrEnv(cfg.URL, envURL)
	apiKey := valueOrEnv(cfg.APIKey, envAPIKey)
	username := valueOrEnv(cfg.Username, envUsername)
	password := valueOrEnv(cfg.Password, envPassword)
	totpSecret := valueOrEnv(cfg.TOTPSecret, envTOTPSecret)
	if url == "" {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Missing panel URL",
			"Set url in the provider block or the "+envURL+" environment variable.")
	}
	if apiKey == "" && username == "" {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Missing API key",
			"Set api_key in the provider block or the "+envAPIKey+" environment variable.")
	}
	if username != "" && password == "" {
		resp.Diagnostics.AddAttributeError(path.Root("password"), "Missing password",
			"username is set, so set password in the provider block or the "+envPassword+" environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	ua := "terraform-provider-calagopus/" + p.version
	data := &providerData{}
	if apiKey != "" {
		c, err := client.New(url, apiKey, client.WithUserAgent(ua))
		if err != nil {
			resp.Diagnostics.AddError("Invalid provider configuration", err.Error())
			return
		}
		data.api = c
	}
	if username != "" {
		data.login = &loginConfig{url: url, userAgent: ua, opts: client.LoginOptions{
			Username: username, Password: password, TOTPSecret: totpSecret,
		}}
	}
	resp.DataSourceData = data
	resp.ResourceData = data
	resp.EphemeralResourceData = data
}

func (p *calagopusProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newLocationResource,
		newRoleResource,
		newNestResource,
		newEggRepositoryResource,
		newSettingsResource,
		newSessionSettingsResource,
		newNodeResource,
		newNodeAllocationsResource,
		newUserResource,
		newEggResource,
		newEggConfigurationResource,
		newBackupConfigurationResource,
		newServerResource,
		newOAuthProviderResource,
		newOAuthMappingResource,
		newDatabaseHostResource,
		newLocationDatabaseHostResource,
		newNodeDatabaseHostResource,
		newSystemBackupPolicyResource,
		newMountResource,
		newEggMountResource,
		newNodeMountResource,
		newServerMountResource,
	}
}

func (p *calagopusProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		newLocationDataSource,
		newRoleDataSource,
		newNestDataSource,
		newEggRepositoryDataSource,
		newNodeDataSource,
		newNodeAllocationsDataSource,
		newUserDataSource,
		newEggDataSource,
		newMountDataSource,
	}
}

func (p *calagopusProvider) EphemeralResources(_ context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{
		newNodeTokenEphemeralResource,
		newNodeConfigurationEphemeralResource,
	}
}

func valueOrEnv(v types.String, env string) string {
	if !v.IsNull() {
		return v.ValueString()
	}
	return os.Getenv(env)
}
