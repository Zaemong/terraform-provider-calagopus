package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                   = (*eggRepositoryResource)(nil)
	_ resource.ResourceWithConfigure      = (*eggRepositoryResource)(nil)
	_ resource.ResourceWithImportState    = (*eggRepositoryResource)(nil)
	_ resource.ResourceWithValidateConfig = (*eggRepositoryResource)(nil)
)

func newEggRepositoryResource() resource.Resource {
	return &eggRepositoryResource{}
}

type eggRepositoryResource struct {
	client *client.Client
}

type eggRepositoryModel struct {
	ID              types.String              `tfsdk:"id"`
	Name            types.String              `tfsdk:"name"`
	Description     types.String              `tfsdk:"description"`
	GitRepository   types.String              `tfsdk:"git_repository"`
	Credentials     *eggRepositoryCredentials `tfsdk:"credentials"`
	SSHHostKey      types.String              `tfsdk:"ssh_host_key"`
	DefaultNestUUID types.String              `tfsdk:"default_nest_uuid"`
	AutoSync        types.Bool                `tfsdk:"auto_sync"`
	Created         types.String              `tfsdk:"created"`
}

// eggRepositoryCredentials holds the credentials block. The secrets are write-only:
// Terraform sends them to the panel and never stores them in state. The panel does
// not return them either, so secret_version is the only way to tell Terraform that
// a secret changed.
type eggRepositoryCredentials struct {
	Type          types.String `tfsdk:"type"`
	Username      types.String `tfsdk:"username"`
	PasswordWO    types.String `tfsdk:"password_wo"`
	PrivateKeyWO  types.String `tfsdk:"private_key_wo"`
	PassphraseWO  types.String `tfsdk:"passphrase_wo"`
	SecretVersion types.Int64  `tfsdk:"secret_version"`
}

// toAPI builds the request credentials from the configuration, which is the only
// place the write-only secrets are available. A missing block means no credentials.
func (c *eggRepositoryCredentials) toAPI() *client.EggRepositoryCredentials {
	if c == nil {
		return &client.EggRepositoryCredentials{Type: client.CredentialsNone}
	}
	out := &client.EggRepositoryCredentials{
		Type:     c.Type.ValueString(),
		Username: c.Username.ValueString(),
	}
	switch out.Type {
	case client.CredentialsPassword:
		out.Password = c.PasswordWO.ValueString()
	case client.CredentialsPrivateKey:
		out.PrivateKey = c.PrivateKeyWO.ValueString()
		out.Passphrase = stringPtr(c.PassphraseWO)
	}
	return out
}

// fromAPI copies a panel response into m. prior is the state or plan before the
// call; its secret_version and the spelling of its SSH host key are kept.
func (m *eggRepositoryModel) fromAPI(r *client.EggRepository, prior *eggRepositoryModel) {
	m.ID = types.StringValue(r.UUID)
	m.Name = types.StringValue(r.Name)
	m.Description = types.StringPointerValue(r.Description)
	m.GitRepository = types.StringValue(r.GitRepository)
	m.DefaultNestUUID = types.StringPointerValue(r.DefaultNestUUID())
	m.AutoSync = types.BoolValue(r.AutoSync)
	m.Created = formatTime(r.Created)

	m.SSHHostKey = types.StringPointerValue(r.SSHHostKey)
	if prior != nil && r.SSHHostKey != nil && sameSSHKey(prior.SSHHostKey.ValueString(), *r.SSHHostKey) {
		m.SSHHostKey = prior.SSHHostKey
	}

	if r.Credentials.Type == client.CredentialsNone || r.Credentials.Type == "" {
		m.Credentials = nil
		return
	}
	creds := &eggRepositoryCredentials{
		Type:          types.StringValue(r.Credentials.Type),
		Username:      types.StringValue(r.Credentials.Username),
		PasswordWO:    types.StringNull(),
		PrivateKeyWO:  types.StringNull(),
		PassphraseWO:  types.StringNull(),
		SecretVersion: types.Int64Null(),
	}
	if prior != nil && prior.Credentials != nil {
		creds.SecretVersion = prior.Credentials.SecretVersion
	}
	m.Credentials = creds
}

// isHTTPURL reports whether v is a known http:// or https:// URL.
func isHTTPURL(v types.String) bool {
	if v.IsNull() || v.IsUnknown() {
		return false
	}
	s := strings.ToLower(v.ValueString())
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// sameSSHKey reports whether two OpenSSH public keys ("<algorithm> <base64> [comment]")
// are the same key. The panel stores keys without the comment.
func sameSSHKey(a, b string) bool {
	fa, fb := strings.Fields(a), strings.Fields(b)
	return len(fa) >= 2 && len(fb) >= 2 && fa[0] == fb[0] && fa[1] == fb[1]
}

func (r *eggRepositoryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_egg_repository"
}

func (r *eggRepositoryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A Git repository of eggs. The panel syncs it in the background after it is created " +
			"and only logs a failed sync. Syncing does not install eggs into nests. " +
			"Names and Git repository URLs are unique in the panel. Needs Terraform 1.11 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the egg repository, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name of the egg repository. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				Description: "Description of the egg repository.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"git_repository": schema.StringAttribute{
				Description: "URL of the Git repository: http, https, ssh, or scp-style (user@host:path). " +
					"The panel does not follow redirects for HTTPS. Must be unique.",
				Required: true,
			},
			"credentials": schema.SingleNestedAttribute{
				Description: "Credentials for the Git repository. Leave out for a public HTTPS repository. " +
					"SSH repositories need private_key credentials and ssh_host_key.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"type": schema.StringAttribute{
						Description: "password or private_key.",
						Required:    true,
						Validators: []validator.String{
							stringvalidator.OneOf(client.CredentialsPassword, client.CredentialsPrivateKey),
						},
					},
					"username": schema.StringAttribute{
						Description: "User name for the Git server. For SSH, usually git.",
						Required:    true,
						Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
					},
					"password_wo": schema.StringAttribute{
						Description: "Password or access token, for type password. Write-only: not stored in state.",
						Optional:    true,
						Sensitive:   true,
						WriteOnly:   true,
						Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
					},
					"private_key_wo": schema.StringAttribute{
						Description: "Private key in OpenSSH or PEM format, for type private_key. Write-only: not stored in state.",
						Optional:    true,
						Sensitive:   true,
						WriteOnly:   true,
						Validators:  []validator.String{stringvalidator.LengthBetween(1, 16384)},
					},
					"passphrase_wo": schema.StringAttribute{
						Description: "Passphrase of the private key, if it has one. Write-only: not stored in state.",
						Optional:    true,
						Sensitive:   true,
						WriteOnly:   true,
						Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
					},
					"secret_version": schema.Int64Attribute{
						Description: "Change this number to send the write-only secrets again, for example " +
							"after rotating the password. Terraform cannot see changes to write-only values.",
						Optional: true,
					},
				},
			},
			"ssh_host_key": schema.StringAttribute{
				Description: "Public host key of the SSH server, as \"<algorithm> <base64>\" (one line of " +
					"ssh-keyscan without the host name). Required for SSH repositories.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 8192),
					stringvalidator.RegexMatches(sshKeyRegexp, `must look like "ssh-ed25519 AAAA..."`),
				},
			},
			"default_nest_uuid": schema.StringAttribute{
				Description: "UUID of the nest the panel suggests when installing eggs from this repository.",
				Optional:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"auto_sync": schema.BoolAttribute{
				Description: "Whether the panel syncs the repository every day at 03:00 UTC. Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"created": schema.StringAttribute{
				Description:   "Time the egg repository was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *eggRepositoryResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg eggRepositoryModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The panel drops the host key of an HTTP(S) repository, which would show up as
	// a diff on every plan.
	if !cfg.SSHHostKey.IsNull() && isHTTPURL(cfg.GitRepository) {
		resp.Diagnostics.AddAttributeError(path.Root("ssh_host_key"), "SSH host key on an HTTP repository",
			"ssh_host_key is only used with SSH repositories. Remove it, or use an SSH URL.")
	}

	if cfg.Credentials == nil || cfg.Credentials.Type.IsUnknown() {
		return
	}
	c := cfg.Credentials
	p := path.Root("credentials")

	requireSet := func(v types.String, name string) {
		if v.IsNull() {
			resp.Diagnostics.AddAttributeError(p.AtName(name), "Missing credential",
				fmt.Sprintf("credentials of type %s need %s.", c.Type.ValueString(), name))
		}
	}
	forbidSet := func(v types.String, name string) {
		if !v.IsNull() {
			resp.Diagnostics.AddAttributeError(p.AtName(name), "Unused credential",
				fmt.Sprintf("credentials of type %s do not use %s.", c.Type.ValueString(), name))
		}
	}

	switch c.Type.ValueString() {
	case client.CredentialsPassword:
		requireSet(c.PasswordWO, "password_wo")
		forbidSet(c.PrivateKeyWO, "private_key_wo")
		forbidSet(c.PassphraseWO, "passphrase_wo")
	case client.CredentialsPrivateKey:
		requireSet(c.PrivateKeyWO, "private_key_wo")
		forbidSet(c.PasswordWO, "password_wo")
	}
}

func (r *eggRepositoryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

// planAndConfig reads the plan, and the configuration for the write-only secrets.
func planAndConfig(ctx context.Context, plan, cfg interface {
	Get(context.Context, any) diag.Diagnostics
}) (p, c eggRepositoryModel, diags diag.Diagnostics) {
	diags.Append(plan.Get(ctx, &p)...)
	diags.Append(cfg.Get(ctx, &c)...)
	return p, c, diags
}

func (r *eggRepositoryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan, cfg, diags := planAndConfig(ctx, req.Plan, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	repo, err := r.client.CreateEggRepository(ctx, client.CreateEggRepositoryRequest{
		Name:            plan.Name.ValueString(),
		Description:     stringPtr(plan.Description),
		GitRepository:   plan.GitRepository.ValueString(),
		Credentials:     cfg.Credentials.toAPI(),
		SSHHostKey:      stringPtr(plan.SSHHostKey),
		DefaultNestUUID: stringPtr(plan.DefaultNestUUID),
		AutoSync:        plan.AutoSync.ValueBool(),
	})
	if client.IsConflict(err) {
		resp.Diagnostics.AddError("Egg repository already exists",
			fmt.Sprintf("The panel already has an egg repository named %q or with the Git repository %q. "+
				"To manage it with Terraform, import it:\n\n  terraform import <address> <name or UUID>\n\n%s",
				plan.Name.ValueString(), plan.GitRepository.ValueString(), err))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create egg repository", err.Error())
		return
	}

	prior := plan
	plan.fromAPI(repo, &prior)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *eggRepositoryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state eggRepositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repo, err := r.client.GetEggRepository(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read egg repository", err.Error())
		return
	}

	prior := state
	state.fromAPI(repo, &prior)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *eggRepositoryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan, cfg, diags := planAndConfig(ctx, req.Plan, req.Config)
	resp.Diagnostics.Append(diags...)
	var state eggRepositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Send every attribute, credentials included. The panel keeps credentials only
	// when they are sent, and resets them when git_repository moves to another host.
	id := state.ID.ValueString()
	err := r.client.UpdateEggRepository(ctx, id, client.UpdateEggRepositoryRequest{
		Name:            plan.Name.ValueStringPointer(),
		Description:     client.FromPtr(stringPtr(plan.Description)),
		GitRepository:   plan.GitRepository.ValueStringPointer(),
		Credentials:     cfg.Credentials.toAPI(),
		SSHHostKey:      client.FromPtr(stringPtr(plan.SSHHostKey)),
		DefaultNestUUID: client.FromPtr(stringPtr(plan.DefaultNestUUID)),
		AutoSync:        plan.AutoSync.ValueBoolPointer(),
	})
	if client.IsConflict(err) {
		resp.Diagnostics.AddError("Egg repository name or URL already in use",
			fmt.Sprintf("Another egg repository is named %q or uses %q.\n\n%s",
				plan.Name.ValueString(), plan.GitRepository.ValueString(), err))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to update egg repository", err.Error())
		return
	}

	repo, err := r.client.GetEggRepository(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read egg repository after update", err.Error())
		return
	}
	prior := plan
	plan.fromAPI(repo, &prior)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *eggRepositoryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state eggRepositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteEggRepository(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete egg repository", err.Error())
	}
}

// ImportState accepts a UUID or an egg repository name.
func (r *eggRepositoryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "egg repository", r.client.FindEggRepositoryByName,
		func(repo *client.EggRepository) string { return repo.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
