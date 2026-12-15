package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                = (*oauthProviderResource)(nil)
	_ resource.ResourceWithConfigure   = (*oauthProviderResource)(nil)
	_ resource.ResourceWithImportState = (*oauthProviderResource)(nil)
)

var (
	iconRegexp       = regexp.MustCompile(`^[a-z0-9-]+(:[a-z0-9-]+)+$`)
	infoURLKeyRegexp = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// jsonPathValidator catches the most common mistake, a path without the root
// $; the panel checks the rest.
func jsonPathValidator() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`^\$`), "must be a JSONPath starting with $, such as $.sub")
}

func newOAuthProviderResource() resource.Resource {
	return &oauthProviderResource{}
}

type oauthProviderResource struct {
	data *providerData
}

type oauthProviderModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	Description          types.String `tfsdk:"description"`
	Icon                 types.String `tfsdk:"icon"`
	Enabled              types.Bool   `tfsdk:"enabled"`
	LoginViewable        types.Bool   `tfsdk:"login_viewable"`
	LoginOnly            types.Bool   `tfsdk:"login_only"`
	LoginBypassTwoFactor types.Bool   `tfsdk:"login_bypass_two_factor"`
	LinkViewable         types.Bool   `tfsdk:"link_viewable"`
	APILinkable          types.Bool   `tfsdk:"api_linkable"`
	UserManageable       types.Bool   `tfsdk:"user_manageable"`
	BasicAuth            types.Bool   `tfsdk:"basic_auth"`
	PKCE                 types.Bool   `tfsdk:"pkce"`
	ClientID             types.String `tfsdk:"client_id"`
	ClientSecretWO       types.String `tfsdk:"client_secret_wo"`
	ClientSecretVersion  types.Int64  `tfsdk:"client_secret_version"`
	AuthURL              types.String `tfsdk:"auth_url"`
	TokenURL             types.String `tfsdk:"token_url"`
	InfoURL              types.String `tfsdk:"info_url"`
	InfoURLs             types.Map    `tfsdk:"info_urls"`
	Scopes               types.List   `tfsdk:"scopes"`
	IdentifierPath       types.String `tfsdk:"identifier_path"`
	EmailPath            types.String `tfsdk:"email_path"`
	UsernamePath         types.String `tfsdk:"username_path"`
	NameFirstPath        types.String `tfsdk:"name_first_path"`
	NameLastPath         types.String `tfsdk:"name_last_path"`
	AvatarURLTemplate    types.String `tfsdk:"avatar_url_template"`
	AvatarOverwrite      types.Bool   `tfsdk:"avatar_overwrite"`
	Created              types.String `tfsdk:"created"`
}

func (r *oauthProviderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_provider"
}

func urlAttr(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: desc, Required: true,
		Validators: []validator.String{stringvalidator.LengthBetween(3, 255)},
	}
}

func jsonPathAttr(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: desc + " A JSONPath (RFC 9535) into the user info JSON, such as $.email.",
		Optional:    true,
		Validators:  []validator.String{stringvalidator.LengthBetween(1, 255), jsonPathValidator()},
	}
}

func (r *oauthProviderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An OAuth 2.0 provider that users can sign in with or link to their account. Turning on " +
			"login_bypass_two_factor or api_linkable, and changing how the provider identifies users " +
			"(client_id, the URLs, scopes, identifier_path, login_only, login_bypass_two_factor, " +
			"user_manageable, api_linkable), needs an administrator session: set username and password " +
			"in the provider block.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the OAuth provider, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name shown on the sign-in button. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				Description: "Description.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"icon": schema.StringAttribute{
				Description: "Icon, such as fontawesome:brands:github.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 128),
					stringvalidator.RegexMatches(iconRegexp, "must be an icon identifier like fontawesome:solid:house"),
				},
			},
			"enabled":                 boolDefault("Whether the provider can be used. Default: true.", true),
			"login_viewable":          boolDefault("Whether the sign-in page shows the provider. Default: true.", true),
			"login_only":              boolDefault("Whether the provider can only sign in existing users, never link accounts. Default: false.", false),
			"login_bypass_two_factor": boolDefault("Whether signing in with the provider skips two-factor authentication. Default: false.", false),
			"link_viewable":           boolDefault("Whether account settings show the provider for linking. Default: true.", true),
			"api_linkable":            boolDefault("Whether API keys may link accounts to the provider. Default: false.", false),
			"user_manageable":         boolDefault("Whether users may link and unlink the provider themselves. Default: true.", true),
			"basic_auth":              boolDefault("Whether to send the client credentials with HTTP basic authentication. Default: false.", false),
			"pkce":                    boolDefault("Whether to use PKCE. Default: false.", false),
			"client_id": schema.StringAttribute{
				Description: "OAuth client ID.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(3, 255)},
			},
			"client_secret_wo": schema.StringAttribute{
				Description: "OAuth client secret. Leave it unset for a public client with PKCE. Write-only: " +
					"sent on create and when client_secret_version changes, never kept in state.",
				Optional:   true,
				Sensitive:  true,
				WriteOnly:  true,
				Validators: []validator.String{stringvalidator.LengthBetween(3, 255)},
			},
			"client_secret_version": schema.Int64Attribute{
				Description: "Change this number to send client_secret_wo again. If client_secret_wo is unset " +
					"then, the panel's secret is removed.",
				Optional: true,
			},
			"auth_url":  urlAttr("Authorization endpoint."),
			"token_url": urlAttr("Token endpoint."),
			"info_url":  urlAttr("User info endpoint."),
			"info_urls": schema.MapAttribute{
				Description: "More user info endpoints by name. Matchers of mappings read them with source.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Map{
					mapvalidator.KeysAre(stringvalidator.RegexMatches(infoURLKeyRegexp, "must be 1-64 characters of a-z, A-Z, 0-9, _ or -")),
				},
			},
			"scopes": schema.ListAttribute{
				Description: "Scopes to request. Default: none.",
				Optional:    true, Computed: true,
				ElementType: types.StringType,
				Default:     listdefault.StaticValue(types.ListValueMust(types.StringType, nil)),
				Validators: []validator.List{
					listvalidator.SizeAtMost(255),
					listvalidator.ValueStringsAre(stringvalidator.LengthAtMost(255)),
				},
			},
			"identifier_path": schema.StringAttribute{
				Description: "JSONPath (RFC 9535) in the user info JSON to the ID of the user, such as $.sub.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(3, 255), jsonPathValidator()},
			},
			"email_path":      jsonPathAttr("Path to the email address, for new accounts."),
			"username_path":   jsonPathAttr("Path to the username, for new accounts."),
			"name_first_path": jsonPathAttr("Path to the first name, for new accounts."),
			"name_last_path":  jsonPathAttr("Path to the last name, for new accounts."),
			"avatar_url_template": schema.StringAttribute{
				Description: "URL of the user's avatar, with fields of the user info JSON in braces.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"avatar_overwrite": boolDefault("Whether every sign-in replaces the user's avatar. Default: false.", false),
			"created": schema.StringAttribute{
				Description:   "Time the provider was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *oauthProviderResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	d, diags := providerDataFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if d == nil || diags.HasError() {
		return
	}
	if _, err := d.apiClient(); err != nil {
		resp.Diagnostics.AddError("Missing API key", err.Error())
		return
	}
	r.data = d
}

func (r *oauthProviderResource) call(ctx context.Context, session bool, fn func(*client.Client) error) error {
	if session {
		return r.data.withSession(ctx, fn)
	}
	return fn(r.data.api)
}

func (m *oauthProviderModel) request(ctx context.Context) (client.OAuthProviderRequest, error) {
	infoURLs, diags := stringMap(ctx, m.InfoURLs)
	if diags.HasError() {
		return client.OAuthProviderRequest{}, fmt.Errorf("info_urls: %v", diags)
	}
	scopes := []string{}
	if !m.Scopes.IsNull() {
		if diags := m.Scopes.ElementsAs(ctx, &scopes, false); diags.HasError() {
			return client.OAuthProviderRequest{}, fmt.Errorf("scopes: %v", diags)
		}
	}
	return client.OAuthProviderRequest{
		Name:                 m.Name.ValueString(),
		Description:          stringPtr(m.Description),
		Icon:                 stringPtr(m.Icon),
		Enabled:              m.Enabled.ValueBool(),
		LoginViewable:        m.LoginViewable.ValueBool(),
		LoginOnly:            m.LoginOnly.ValueBool(),
		LoginBypassTwoFactor: m.LoginBypassTwoFactor.ValueBool(),
		LinkViewable:         m.LinkViewable.ValueBool(),
		APILinkable:          m.APILinkable.ValueBool(),
		UserManageable:       m.UserManageable.ValueBool(),
		BasicAuth:            m.BasicAuth.ValueBool(),
		PKCE:                 m.PKCE.ValueBool(),
		ClientID:             m.ClientID.ValueString(),
		AuthURL:              m.AuthURL.ValueString(),
		TokenURL:             m.TokenURL.ValueString(),
		InfoURL:              m.InfoURL.ValueString(),
		InfoURLs:             infoURLs,
		Scopes:               scopes,
		IdentifierPath:       m.IdentifierPath.ValueString(),
		EmailPath:            stringPtr(m.EmailPath),
		UsernamePath:         stringPtr(m.UsernamePath),
		NameFirstPath:        stringPtr(m.NameFirstPath),
		NameLastPath:         stringPtr(m.NameLastPath),
		AvatarURLTemplate:    stringPtr(m.AvatarURLTemplate),
		AvatarOverwrite:      m.AvatarOverwrite.ValueBool(),
	}, nil
}

func (m *oauthProviderModel) fromAPI(ctx context.Context, p *client.OAuthProvider) error {
	m.ID = types.StringValue(p.UUID)
	m.Name = types.StringValue(p.Name)
	m.Description = types.StringPointerValue(p.Description)
	m.Icon = types.StringPointerValue(p.Icon)
	m.Enabled = types.BoolValue(p.Enabled)
	m.LoginViewable = types.BoolValue(p.LoginViewable)
	m.LoginOnly = types.BoolValue(p.LoginOnly)
	m.LoginBypassTwoFactor = types.BoolValue(p.LoginBypassTwoFactor)
	m.LinkViewable = types.BoolValue(p.LinkViewable)
	m.APILinkable = types.BoolValue(p.APILinkable)
	m.UserManageable = types.BoolValue(p.UserManageable)
	m.BasicAuth = types.BoolValue(p.BasicAuth)
	m.PKCE = types.BoolValue(p.PKCE)
	m.ClientID = types.StringValue(p.ClientID)
	m.ClientSecretWO = types.StringNull()
	m.AuthURL = types.StringValue(p.AuthURL)
	m.TokenURL = types.StringValue(p.TokenURL)
	m.InfoURL = types.StringValue(p.InfoURL)
	m.IdentifierPath = types.StringValue(p.IdentifierPath)
	m.EmailPath = types.StringPointerValue(p.EmailPath)
	m.UsernamePath = types.StringPointerValue(p.UsernamePath)
	m.NameFirstPath = types.StringPointerValue(p.NameFirstPath)
	m.NameLastPath = types.StringPointerValue(p.NameLastPath)
	m.AvatarURLTemplate = types.StringPointerValue(p.AvatarURLTemplate)
	m.AvatarOverwrite = types.BoolValue(p.AvatarOverwrite)
	m.Created = formatTime(p.Created)
	scopes, diags := types.ListValueFrom(ctx, types.StringType, append([]string{}, p.Scopes...))
	m.Scopes = scopes
	var d diag.Diagnostics
	if len(p.InfoURLs) > 0 || !m.InfoURLs.IsNull() {
		m.InfoURLs, d = types.MapValueFrom(ctx, types.StringType, nonNilMap(p.InfoURLs))
		diags.Append(d...)
	}
	if diags.HasError() {
		return fmt.Errorf("%v", diags)
	}
	return nil
}

func (r *oauthProviderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg oauthProviderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, err := plan.request(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	body.ClientSecret = client.FromPtr(stringPtr(cfg.ClientSecretWO))
	session := plan.LoginBypassTwoFactor.ValueBool() || plan.APILinkable.ValueBool()
	var p *client.OAuthProvider
	err = r.call(ctx, session, func(c *client.Client) error {
		var err error
		p, err = c.CreateOAuthProvider(ctx, body)
		return err
	})
	if client.IsConflict(err) {
		summary, detail := existsError("OAuth provider", body.Name, err)
		resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create OAuth provider", err.Error())
		return
	}
	if err := plan.fromAPI(ctx, p); err != nil {
		resp.Diagnostics.AddError("Failed to read OAuth provider", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *oauthProviderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state oauthProviderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.data.api.GetOAuthProvider(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err == nil {
		err = state.fromAPI(ctx, p)
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read OAuth provider", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// changesIdentity mirrors UpdateOAuthProviderOptions::changes_identity: the
// changes only an administrator signed in with a session may make.
func (m *oauthProviderModel) changesIdentity(old *oauthProviderModel) bool {
	return !m.ClientID.Equal(old.ClientID) || !m.AuthURL.Equal(old.AuthURL) ||
		!m.TokenURL.Equal(old.TokenURL) || !m.InfoURL.Equal(old.InfoURL) ||
		!m.InfoURLs.Equal(old.InfoURLs) || !m.Scopes.Equal(old.Scopes) ||
		!m.IdentifierPath.Equal(old.IdentifierPath) || !m.LoginOnly.Equal(old.LoginOnly) ||
		!m.LoginBypassTwoFactor.Equal(old.LoginBypassTwoFactor) ||
		!m.UserManageable.Equal(old.UserManageable) || !m.APILinkable.Equal(old.APILinkable)
}

func (r *oauthProviderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg, state oauthProviderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, err := plan.request(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	if !plan.ClientSecretVersion.Equal(state.ClientSecretVersion) {
		body.ClientSecret = client.FromPtr(stringPtr(cfg.ClientSecretWO))
		if cfg.ClientSecretWO.IsNull() {
			body.ClientSecret = client.Null[string]()
		}
	}
	id := state.ID.ValueString()
	err = r.call(ctx, plan.changesIdentity(&state), func(c *client.Client) error {
		return c.UpdateOAuthProvider(ctx, id, body)
	})
	if err != nil {
		if client.IsConflict(err) && !plan.Name.Equal(state.Name) {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "OAuth provider name already in use", err.Error())
			return
		}
		resp.Diagnostics.AddError("Failed to update OAuth provider", err.Error())
		return
	}
	p, err := r.data.api.GetOAuthProvider(ctx, id)
	if err == nil {
		err = plan.fromAPI(ctx, p)
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read OAuth provider after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *oauthProviderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state oauthProviderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.api.DeleteOAuthProvider(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete OAuth provider", err.Error())
	}
}

// ImportState accepts a UUID or a name. client_secret_wo cannot be imported.
func (r *oauthProviderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "OAuth provider", r.data.api.FindOAuthProviderByName,
		func(p *client.OAuthProvider) string { return p.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
