package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                     = (*oauthMappingResource)(nil)
	_ resource.ResourceWithConfigure        = (*oauthMappingResource)(nil)
	_ resource.ResourceWithImportState      = (*oauthMappingResource)(nil)
	_ resource.ResourceWithConfigValidators = (*oauthMappingResource)(nil)
)

func newOAuthMappingResource() resource.Resource {
	return &oauthMappingResource{}
}

type oauthMappingResource struct {
	client *client.Client
}

type oauthMappingModel struct {
	ID                types.String `tfsdk:"id"`
	OAuthProviderUUID types.String `tfsdk:"oauth_provider_uuid"`
	Name              types.String `tfsdk:"name"`
	MatcherJSON       types.String `tfsdk:"matcher_json"`
	Role              types.Object `tfsdk:"role"`
	ServerSubuser     types.Object `tfsdk:"server_subuser"`
	Created           types.String `tfsdk:"created"`
}

type oauthRoleMappingModel struct {
	RoleUUID        types.String `tfsdk:"role_uuid"`
	RevokeUnmatched types.Bool   `tfsdk:"revoke_unmatched"`
}

var oauthRoleMappingType = map[string]attr.Type{"role_uuid": types.StringType, "revoke_unmatched": types.BoolType}

type oauthSubuserMappingModel struct {
	ServerUUID      types.String `tfsdk:"server_uuid"`
	Permissions     types.Set    `tfsdk:"permissions"`
	IgnoredFiles    types.List   `tfsdk:"ignored_files"`
	RevokeUnmatched types.Bool   `tfsdk:"revoke_unmatched"`
}

var oauthSubuserMappingType = map[string]attr.Type{
	"server_uuid": types.StringType, "permissions": types.SetType{ElemType: types.StringType},
	"ignored_files": types.ListType{ElemType: types.StringType}, "revoke_unmatched": types.BoolType,
}

// wire forms of OAuthProviderMappingType
type oauthMappingWire struct {
	Type            string   `json:"type"`
	RoleUUID        string   `json:"role_uuid,omitempty"`
	ServerUUID      string   `json:"server_uuid,omitempty"`
	Permissions     []string `json:"permissions,omitempty"`
	IgnoredFiles    []string `json:"ignored_files,omitempty"`
	RevokeUnmatched bool     `json:"revoke_unmatched"`
}

func (r *oauthMappingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_provider_mapping"
}

func (r *oauthMappingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A rule that gives users who sign in with an OAuth provider a role, or makes them a " +
			"subuser of a server, when the matcher matches their user info. Set role or server_subuser.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the mapping, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"oauth_provider_uuid": schema.StringAttribute{
				Description:   "UUID of the OAuth provider. Changing it replaces the mapping.",
				Required:      true,
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Description: "Name.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"matcher_json": schema.StringAttribute{
				Description: "Matcher as JSON, written with jsonencode. A matcher has a type: none (always " +
					"matches), never, and, or (with matchers), not (with matcher), scopes (with scopes), or " +
					"field_exists, field_equals, field_contains, field_starts_with, field_ends_with (with path, a " +
					"JSONPath such as $.email, an optional source naming one of the provider's info_urls, and equals, contains, " +
					"starts_with or ends_with). and, or and not nest at most 3 deep.",
				Required:   true,
				Validators: []validator.String{jsonObjectValidator{}},
			},
			"role": schema.SingleNestedAttribute{
				Description: "Give matching users a role.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"role_uuid": schema.StringAttribute{
						Description: "UUID of the role.",
						Required:    true,
						Validators:  []validator.String{uuidValidator()},
					},
					"revoke_unmatched": boolDefault("Whether to take the role away from users who no longer match. Default: false.", false),
				},
			},
			"server_subuser": schema.SingleNestedAttribute{
				Description: "Make matching users subusers of a server.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"server_uuid": schema.StringAttribute{
						Description: "UUID of the server.",
						Required:    true,
						Validators:  []validator.String{uuidValidator()},
					},
					"permissions": schema.SetAttribute{
						Description: "Server permissions of the subuser, such as control.console.",
						Required:    true,
						ElementType: types.StringType,
					},
					"ignored_files": schema.ListAttribute{
						Description: "Files the subuser cannot see, in .gitignore syntax. Default: none.",
						Optional:    true, Computed: true,
						ElementType: types.StringType,
						Default:     listdefault.StaticValue(types.ListValueMust(types.StringType, nil)),
					},
					"revoke_unmatched": boolDefault("Whether to remove users who no longer match. Default: false.", false),
				},
			},
			"created": schema.StringAttribute{
				Description:   "Time the mapping was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *oauthMappingResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("role"), path.MatchRoot("server_subuser")),
	}
}

func (r *oauthMappingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

// canonicalJSON drops null members and sorts keys, so that a matcher written
// in the configuration compares equal to the panel's form of it.
func canonicalJSON(doc string) (string, error) {
	var v any
	if err := json.Unmarshal([]byte(doc), &v); err != nil {
		return "", err
	}
	var strip func(any) any
	strip = func(v any) any {
		switch t := v.(type) {
		case map[string]any:
			for k, e := range t {
				if e == nil {
					delete(t, k)
				} else {
					t[k] = strip(e)
				}
			}
		case []any:
			for i, e := range t {
				t[i] = strip(e)
			}
		}
		return v
	}
	b, err := json.Marshal(strip(v))
	return string(b), err
}

func (m *oauthMappingModel) request(ctx context.Context) (client.OAuthMappingRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	w := oauthMappingWire{}
	if !m.Role.IsNull() {
		var role oauthRoleMappingModel
		diags.Append(m.Role.As(ctx, &role, basetypes.ObjectAsOptions{})...)
		w = oauthMappingWire{Type: "role", RoleUUID: role.RoleUUID.ValueString(), RevokeUnmatched: role.RevokeUnmatched.ValueBool()}
	} else {
		var sub oauthSubuserMappingModel
		diags.Append(m.ServerSubuser.As(ctx, &sub, basetypes.ObjectAsOptions{})...)
		perms, d := stringSet(ctx, sub.Permissions)
		diags.Append(d...)
		ignored := []string{}
		if !sub.IgnoredFiles.IsNull() {
			diags.Append(sub.IgnoredFiles.ElementsAs(ctx, &ignored, false)...)
		}
		w = oauthMappingWire{Type: "server_subuser", ServerUUID: sub.ServerUUID.ValueString(),
			Permissions: perms, IgnoredFiles: ignored, RevokeUnmatched: sub.RevokeUnmatched.ValueBool()}
	}
	// server_subuser needs its lists even when they are empty, so the mapping is
	// encoded per type.
	var fields map[string]any
	if w.Type == "role" {
		fields = map[string]any{"type": w.Type, "role_uuid": w.RoleUUID, "revoke_unmatched": w.RevokeUnmatched}
	} else {
		fields = map[string]any{
			"type": w.Type, "server_uuid": w.ServerUUID, "permissions": w.Permissions,
			"ignored_files": w.IgnoredFiles, "revoke_unmatched": w.RevokeUnmatched,
		}
	}
	mapping, err := json.Marshal(fields)
	if err != nil {
		diags.AddError("Failed to encode mapping", err.Error())
	}
	return client.OAuthMappingRequest{
		Name:    stringPtr(m.Name),
		Matcher: json.RawMessage(m.MatcherJSON.ValueString()),
		Mapping: mapping,
	}, diags
}

func (m *oauthMappingModel) fromAPI(ctx context.Context, provider string, o *client.OAuthMapping) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(o.UUID)
	m.OAuthProviderUUID = types.StringValue(provider)
	m.Name = types.StringPointerValue(o.Name)
	m.Created = formatTime(o.Created)

	panel, err := canonicalJSON(string(o.Matcher))
	if err != nil {
		diags.AddError("Failed to decode matcher", err.Error())
		return diags
	}
	if prior, err := canonicalJSON(m.MatcherJSON.ValueString()); m.MatcherJSON.IsNull() || err != nil || prior != panel {
		m.MatcherJSON = types.StringValue(panel)
	}

	var w oauthMappingWire
	if err := json.Unmarshal(o.Mapping, &w); err != nil {
		diags.AddError("Failed to decode mapping", err.Error())
		return diags
	}
	m.Role = types.ObjectNull(oauthRoleMappingType)
	m.ServerSubuser = types.ObjectNull(oauthSubuserMappingType)
	var d diag.Diagnostics
	switch w.Type {
	case "role":
		m.Role, d = types.ObjectValue(oauthRoleMappingType, map[string]attr.Value{
			"role_uuid": types.StringValue(w.RoleUUID), "revoke_unmatched": types.BoolValue(w.RevokeUnmatched),
		})
	case "server_subuser":
		perms, d1 := types.SetValueFrom(ctx, types.StringType, append([]string{}, w.Permissions...))
		ignored, d2 := types.ListValueFrom(ctx, types.StringType, append([]string{}, w.IgnoredFiles...))
		diags.Append(d1...)
		diags.Append(d2...)
		m.ServerSubuser, d = types.ObjectValue(oauthSubuserMappingType, map[string]attr.Value{
			"server_uuid": types.StringValue(w.ServerUUID), "permissions": perms,
			"ignored_files": ignored, "revoke_unmatched": types.BoolValue(w.RevokeUnmatched),
		})
	default:
		diags.AddError("Unknown mapping type", fmt.Sprintf("The panel returned mapping type %q.", w.Type))
	}
	diags.Append(d...)
	return diags
}

func (r *oauthMappingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan oauthMappingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := plan.request(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	provider := plan.OAuthProviderUUID.ValueString()
	o, err := r.client.CreateOAuthMapping(ctx, provider, body)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create OAuth provider mapping", err.Error())
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, provider, o)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *oauthMappingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state oauthMappingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	provider := state.OAuthProviderUUID.ValueString()
	o, err := r.client.GetOAuthMapping(ctx, provider, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read OAuth provider mapping", err.Error())
		return
	}
	resp.Diagnostics.Append(state.fromAPI(ctx, provider, o)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *oauthMappingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state oauthMappingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := plan.request(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	provider, id := state.OAuthProviderUUID.ValueString(), state.ID.ValueString()
	if err := r.client.UpdateOAuthMapping(ctx, provider, id, body); err != nil {
		resp.Diagnostics.AddError("Failed to update OAuth provider mapping", err.Error())
		return
	}
	o, err := r.client.GetOAuthMapping(ctx, provider, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read OAuth provider mapping after update", err.Error())
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, provider, o)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *oauthMappingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state oauthMappingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteOAuthMapping(ctx, state.OAuthProviderUUID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete OAuth provider mapping", err.Error())
	}
}

// ImportState takes "<provider>/<mapping UUID>", the provider by name or UUID.
func (r *oauthMappingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	i := strings.LastIndex(req.ID, "/")
	if i <= 0 || !isUUID(req.ID[i+1:]) {
		resp.Diagnostics.AddError("Invalid import ID", "Import a mapping as <OAuth provider name or UUID>/<mapping UUID>.")
		return
	}
	provider, diags := resolveImportID(ctx, req.ID[:i], "OAuth provider", r.client.FindOAuthProviderByName,
		func(p *client.OAuthProvider) string { return p.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("oauth_provider_uuid"), provider)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID[i+1:])...)
}
