package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                = (*userResource)(nil)
	_ resource.ResourceWithConfigure   = (*userResource)(nil)
	_ resource.ResourceWithImportState = (*userResource)(nil)
)

var usernameRegexp = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

const defaultLanguage = "en"

func newUserResource() resource.Resource {
	return &userResource{}
}

type userResource struct {
	data *providerData
}

type userModel struct {
	ID              types.String `tfsdk:"id"`
	Username        types.String `tfsdk:"username"`
	Email           types.String `tfsdk:"email"`
	NameFirst       types.String `tfsdk:"name_first"`
	NameLast        types.String `tfsdk:"name_last"`
	ExternalID      types.String `tfsdk:"external_id"`
	RoleUUID        types.String `tfsdk:"role_uuid"`
	Admin           types.Bool   `tfsdk:"admin"`
	Frozen          types.Bool   `tfsdk:"frozen"`
	Suspended       types.Bool   `tfsdk:"suspended"`
	Language        types.String `tfsdk:"language"`
	PasswordWO      types.String `tfsdk:"password_wo"`
	PasswordVersion types.Int64  `tfsdk:"password_version"`
	TOTPEnabled     types.Bool   `tfsdk:"totp_enabled"`
	Created         types.String `tfsdk:"created"`
}

// fromAPI copies a panel response into m. The write-only password is never
// stored, and password_version keeps the configured value.
func (m *userModel) fromAPI(u *client.User) {
	m.ID = types.StringValue(u.UUID)
	m.Username = types.StringValue(u.Username)
	m.Email = types.StringValue(u.Email)
	m.NameFirst = types.StringPointerValue(u.NameFirst)
	m.NameLast = types.StringPointerValue(u.NameLast)
	m.ExternalID = types.StringPointerValue(u.ExternalID)
	m.RoleUUID = types.StringPointerValue(u.RoleUUID())
	m.Admin = types.BoolValue(u.Admin)
	m.Frozen = types.BoolValue(u.Frozen)
	m.Suspended = types.BoolValue(u.Suspended)
	m.Language = types.StringValue(u.Language)
	m.PasswordWO = types.StringNull()
	m.TOTPEnabled = types.BoolValue(u.TOTPEnabled)
	m.Created = formatTime(u.Created)
}

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A user of the panel. The panel lets only an administrator signed in with a session " +
			"set admin or role_uuid, change the email or password of a user, or change an administrator. " +
			"For those changes the provider logs in with username, password and totp_secret; other changes " +
			"use the API key. Usernames and emails are unique.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the user, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"username": schema.StringAttribute{
				Description: "Username: 3 to 48 letters, digits or underscores. Must be unique.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(3, 48),
					stringvalidator.RegexMatches(usernameRegexp, "must contain only letters, digits and underscores"),
				},
			},
			"email": schema.StringAttribute{
				Description: "Email address. Must be unique. Changing it needs a session.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(3, 255),
					stringvalidator.RegexMatches(regexp.MustCompile(`^[^@\s]+@[^@\s]+$`), "must be an email address"),
				},
			},
			"name_first": schema.StringAttribute{
				Description: "First name.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"name_last": schema.StringAttribute{
				Description: "Last name.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"external_id": schema.StringAttribute{
				Description: "ID of the user in another system. Must be unique.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"role_uuid": schema.StringAttribute{
				Description: "UUID of the user's role. Setting or changing it needs a session.",
				Optional:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"admin": schema.BoolAttribute{
				Description: "Whether the user is an administrator. Default: false. Setting it, and any change " +
					"to an administrator, needs a session.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"frozen": schema.BoolAttribute{
				Description: "Whether the user is frozen. Default: false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"suspended": schema.BoolAttribute{
				Description: "Whether the user is suspended. Default: false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"language": schema.StringAttribute{
				Description: fmt.Sprintf("Language of the panel for the user, such as en or ja. Default: %s.", defaultLanguage),
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(defaultLanguage),
				Validators:  []validator.String{stringvalidator.LengthBetween(2, 15)},
			},
			"password_wo": schema.StringAttribute{
				Description: "Password, 8 to 512 characters. Write-only: Terraform sends it and does not keep " +
					"it in state. It is sent when the user is created and when password_version changes. " +
					"Changing it later needs a session. Leave it out for users who sign in another way.",
				Optional:   true,
				Sensitive:  true,
				WriteOnly:  true,
				Validators: []validator.String{stringvalidator.LengthBetween(8, 512)},
			},
			"password_version": schema.Int64Attribute{
				Description: "Change this number to send password_wo again. Terraform cannot see changes " +
					"to write-only values.",
				Optional: true,
			},
			"totp_enabled": schema.BoolAttribute{
				Description: "Whether the user has set up two-factor authentication.",
				Computed:    true,
			},
			"created": schema.StringAttribute{
				Description:   "Time the user was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *userResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// call runs fn with the session client when session is true and with the API key
// client otherwise.
func (r *userResource) call(ctx context.Context, session bool, fn func(*client.Client) error) error {
	if session {
		return r.data.withSession(ctx, fn)
	}
	return fn(r.data.api)
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := client.CreateUserRequest{
		RoleUUID:    stringPtr(plan.RoleUUID),
		ExternalID:  stringPtr(plan.ExternalID),
		Username:    plan.Username.ValueString(),
		Email:       plan.Email.ValueString(),
		NameFirst:   stringPtr(plan.NameFirst),
		NameLast:    stringPtr(plan.NameLast),
		Password:    stringPtr(cfg.PasswordWO),
		Admin:       plan.Admin.ValueBool(),
		Frozen:      plan.Frozen.ValueBool(),
		Suspended:   plan.Suspended.ValueBool(),
		VerifyEmail: true,
		Language:    plan.Language.ValueString(),
	}
	session := body.Admin || body.RoleUUID != nil
	var u *client.User
	err := r.call(ctx, session, func(c *client.Client) error {
		var err error
		u, err = c.CreateUser(ctx, body)
		return err
	})
	if client.IsConflict(err) {
		resp.Diagnostics.AddAttributeError(path.Root("username"), "User already exists",
			fmt.Sprintf("The panel already has a user with the username %q or the email %q. To manage it "+
				"with Terraform, import it:\n\n  terraform import <address> %q\n\n%s",
				body.Username, body.Email, body.Username, err))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create user", err.Error())
		return
	}

	plan.fromAPI(u)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, err := r.data.api.GetUser(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read user", err.Error())
		return
	}
	state.fromAPI(u)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, cfg userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := client.UpdateUserRequest{
		ExternalID: client.FromPtr(stringPtr(plan.ExternalID)),
		Username:   client.Value(plan.Username.ValueString()),
		NameFirst:  client.FromPtr(stringPtr(plan.NameFirst)),
		NameLast:   client.FromPtr(stringPtr(plan.NameLast)),
		Frozen:     client.Value(plan.Frozen.ValueBool()),
		Suspended:  client.Value(plan.Suspended.ValueBool()),
		Language:   client.Value(plan.Language.ValueString()),
	}
	// The fields only a session may change are sent only when they change, so a
	// change to the other fields works with the API key.
	session := state.Admin.ValueBool()
	if !plan.Admin.Equal(state.Admin) {
		body.Admin = client.Value(plan.Admin.ValueBool())
		session = true
	}
	if !plan.RoleUUID.Equal(state.RoleUUID) {
		body.RoleUUID = client.FromPtr(stringPtr(plan.RoleUUID))
		session = true
	}
	if !plan.Email.Equal(state.Email) {
		body.Email = client.Value(plan.Email.ValueString())
		session = true
	}
	if !plan.PasswordVersion.Equal(state.PasswordVersion) && !cfg.PasswordWO.IsNull() {
		body.Password = client.Value(cfg.PasswordWO.ValueString())
		session = true
	}

	id := state.ID.ValueString()
	var u *client.User
	err := r.call(ctx, session, func(c *client.Client) error {
		if err := c.UpdateUser(ctx, id, body); err != nil {
			return err
		}
		var err error
		u, err = c.GetUser(ctx, id)
		return err
	})
	if client.IsConflict(err) {
		resp.Diagnostics.AddAttributeError(path.Root("username"), "Username, email or external ID already in use",
			"Another user has the same username, email or external ID.\n\n"+err.Error())
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to update user", err.Error())
		return
	}
	plan.fromAPI(u)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.call(ctx, state.Admin.ValueBool(), func(c *client.Client) error {
		return c.DeleteUser(ctx, state.ID.ValueString())
	})
	switch {
	case err == nil, client.IsNotFound(err):
	case strings.Contains(err.Error(), "user has servers"):
		resp.Diagnostics.AddError("User still owns servers",
			"The panel does not delete a user who owns servers. Delete the servers or give them to "+
				"another user first.\n\n"+err.Error())
	default:
		resp.Diagnostics.AddError("Failed to delete user", err.Error())
	}
}

// ImportState accepts a UUID or a username.
func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "user", r.data.api.FindUserByUsername,
		func(u *client.User) string { return u.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
