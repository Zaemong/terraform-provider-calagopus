package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                   = (*settingsResource)(nil)
	_ resource.ResourceWithConfigure      = (*settingsResource)(nil)
	_ resource.ResourceWithValidateConfig = (*settingsResource)(nil)
)

// settingsResource manages part of the panel's settings. The panel has one
// settings object, so the resource has a fixed id, creating it adopts the
// current settings and destroying it leaves them as they are.
//
// calagopus_settings and calagopus_session_settings share this code. They differ
// in their table and in how they authenticate: the session settings need a
// session of an administrator, which an API key cannot replace.
type settingsResource struct {
	typeName string
	id       string
	desc     string
	table    settingsTable
	session  bool

	data *providerData
}

func newSettingsResource() resource.Resource {
	return &settingsResource{
		typeName: "_settings",
		id:       "settings",
		desc: "Panel settings that an API key with the settings.read and settings.update admin permissions can change. " +
			"Only the attributes you set are managed: the others are not sent and not compared. " +
			"Creating the resource adopts the panel's settings, and destroying it leaves them unchanged. " +
			"Use one calagopus_settings per panel. Needs Terraform 1.11 or later for the write-only secrets.",
		table: apiKeySettings,
	}
}

func newSessionSettingsResource() resource.Resource {
	return &settingsResource{
		typeName: "_session_settings",
		id:       "session_settings",
		desc: "Panel settings that only an administrator logged in with a session can change: mail delivery, storage, " +
			"panel URLs, two-factor, password login and the WebAuthn relying party. An API key is refused even if it " +
			"belongs to an administrator, so the provider logs in with username, password and totp_secret to change them. " +
			"Reads use the API key when the provider has one with settings.read, so only an apply that changes " +
			"something logs in. " +
			"Only the attributes you set are managed. Creating the resource adopts the panel's settings, and " +
			"destroying it leaves them unchanged. Use one calagopus_session_settings per panel. " +
			"Needs Terraform 1.11 or later for the write-only secrets.",
		table:   sessionSettings,
		session: true,
	}
}

func (r *settingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + r.typeName
}

func (r *settingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := r.table.schemaAttributes()
	attrs["id"] = schema.StringAttribute{
		Description:   fmt.Sprintf("Always %q. The panel has one settings object.", r.id),
		Computed:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	resp.Schema = schema.Schema{Description: r.desc, Attributes: attrs}
}

func (r *settingsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	for _, g := range r.table {
		obj, d := g.read(ctx, req.Config)
		resp.Diagnostics.Append(d...)
		if d.HasError() {
			return
		}
		g.validateVariant(obj, &resp.Diagnostics)
	}
	if r.session {
		validateAdditionalURLs(ctx, req.Config, &resp.Diagnostics)
	}
}

// validateAdditionalURLs rejects the primary URL in additional_urls. The panel
// drops it when it saves the list, which would show as a change on every plan.
func validateAdditionalURLs(ctx context.Context, cfg tfsdk.Config, diags *diag.Diagnostics) {
	var url types.String
	var extra types.Set
	diags.Append(cfg.GetAttribute(ctx, path.Root("app").AtName("url"), &url)...)
	diags.Append(cfg.GetAttribute(ctx, path.Root("app").AtName("additional_urls"), &extra)...)
	if diags.HasError() || url.IsNull() || url.IsUnknown() || extra.IsNull() || extra.IsUnknown() {
		return
	}
	for _, e := range extra.Elements() {
		if s, ok := e.(types.String); ok && s.ValueString() == url.ValueString() {
			diags.AddAttributeError(path.Root("app").AtName("additional_urls"), "Primary URL in additional_urls",
				fmt.Sprintf("%q is app.url. The panel removes it from additional_urls; leave it out.", url.ValueString()))
		}
	}
}

func (r *settingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	data, diags := providerDataFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.data = data
}

// call runs fn with a client: the API key client, or for the session settings a
// logged-in session. An expired session is replaced once.
//
// For the session settings, reads (write false) use the API key when there is
// one: the panel lets an API key with settings.read read every setting, and only
// changing the identity settings needs a session. Logging in only to write
// keeps plan, refresh and destroy from creating sessions and from using up the
// panel's limit of 10 two-factor codes per 5 minutes.
func (r *settingsResource) call(ctx context.Context, write bool, fn func(*client.Client) error) error {
	if !r.session {
		c, err := r.data.apiClient()
		if err != nil {
			return err
		}
		return fn(c)
	}
	if !write && r.data != nil && r.data.api != nil {
		err := fn(r.data.api)
		if !client.IsForbidden(err) {
			return err
		}
		// The key lacks settings.read. Read with the session instead.
	}
	return r.data.withSession(ctx, fn)
}

func (r *settingsResource) apply(ctx context.Context, plan tfsdk.Plan, config tfsdk.Config, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	body, d := r.table.body(ctx, plan, config)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	var s client.Settings
	err := r.call(ctx, len(body) > 0, func(c *client.Client) error {
		// An empty PUT is skipped: the panel would still check the settings it
		// has, and Terraform manages none of them.
		if len(body) > 0 {
			if err := c.UpdateSettings(ctx, body); err != nil {
				return err
			}
		}
		var err error
		s, err = c.GetSettings(ctx)
		return err
	})
	if err != nil {
		diags.AddError("Failed to update settings", r.explain(err))
		return diags
	}

	diags.Append(r.table.setState(ctx, s, plan, state)...)
	diags.Append(state.SetAttribute(ctx, path.Root("id"), r.id)...)
	return diags
}

func (r *settingsResource) explain(err error) string {
	if !client.IsForbidden(err) {
		return err.Error()
	}
	if r.session {
		return err.Error() + "\n\nThe user in the provider's username must be an administrator."
	}
	return err.Error() + "\n\nThe API key needs the settings.read and settings.update admin permissions. " +
		"Mail delivery, storage, panel URLs, two-factor, password login and the WebAuthn relying party " +
		"belong in calagopus_session_settings."
}

func (r *settingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(r.apply(ctx, req.Plan, req.Config, &resp.State)...)
}

func (r *settingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.Append(r.apply(ctx, req.Plan, req.Config, &resp.State)...)
}

func (r *settingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var s client.Settings
	err := r.call(ctx, false, func(c *client.Client) error {
		var err error
		s, err = c.GetSettings(ctx)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to read settings", r.explain(err))
		return
	}
	resp.Diagnostics.Append(r.table.setState(ctx, s, req.State, &resp.State)...)
}

// Delete leaves the panel's settings as they are; the panel has no settings to
// delete. Terraform only forgets them.
func (r *settingsResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}
