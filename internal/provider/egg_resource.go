package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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
	_ resource.Resource                     = (*eggResource)(nil)
	_ resource.ResourceWithConfigure        = (*eggResource)(nil)
	_ resource.ResourceWithImportState      = (*eggResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*eggResource)(nil)
	_ resource.ResourceWithConfigValidators = (*eggResource)(nil)
)

// Keys of the resource's private state.
const (
	// eggFingerprintKey holds a hash of the egg as the panel exported it after the
	// last apply. A different hash on refresh means the egg was changed in the panel.
	eggFingerprintKey = "export_fingerprint"
	// eggLatestKey holds the hash of the newest version of the repository egg.
	eggLatestKey = "repository_latest_hash"
)

func newEggResource() resource.Resource {
	return &eggResource{}
}

type eggResource struct {
	client *client.Client
}

type eggModel struct {
	ID               types.String `tfsdk:"id"`
	NestUUID         types.String `tfsdk:"nest_uuid"`
	EggJSON          types.String `tfsdk:"egg_json"`
	RepositoryUUID   types.String `tfsdk:"repository_uuid"`
	RepositoryPath   types.String `tfsdk:"repository_path"`
	FollowRepository types.Bool   `tfsdk:"follow_repository"`
	RepositoryHash   types.String `tfsdk:"repository_hash"`
	Name             types.String `tfsdk:"name"`
	Author           types.String `tfsdk:"author"`
	Description      types.String `tfsdk:"description"`
	DockerImages     types.Map    `tfsdk:"docker_images"`
	StartupCommands  types.Map    `tfsdk:"startup_commands"`
	Variables        types.List   `tfsdk:"variables"`
	Created          types.String `tfsdk:"created"`
}

func (m *eggModel) fromRepository() bool { return !m.RepositoryUUID.IsNull() }

var eggVariableType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"env_variable":  types.StringType,
	"name":          types.StringType,
	"description":   types.StringType,
	"default_value": types.StringType,
	"user_viewable": types.BoolType,
	"user_editable": types.BoolType,
	"secret":        types.BoolType,
	"rules":         types.ListType{ElemType: types.StringType},
}}

// jsonObjectValidator checks that a string holds one JSON object.
type jsonObjectValidator struct{}

func (jsonObjectValidator) Description(context.Context) string { return "must be a JSON object" }
func (v jsonObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (jsonObjectValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &obj); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid egg JSON",
			"The value must be one JSON object, such as an egg exported from Calagopus or Pterodactyl. "+
				"For a YAML egg, use jsonencode(yamldecode(file(...))).\n\n"+err.Error())
	}
}

// fingerprint hashes a JSON document with its keys sorted, so the same egg always
// gives the same hash.
func fingerprint(doc json.RawMessage) (string, error) {
	var v any
	if err := json.Unmarshal(doc, &v); err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func (r *eggResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_egg"
}

func (r *eggResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Description: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		Description: "An egg describes how to install and run one kind of game server. The egg comes " +
			"either from an egg file (egg_json) or from an egg repository (repository_uuid and " +
			"repository_path). Changes made to the egg in the panel show up in the plan, and apply " +
			"puts the file or the repository version back. Names are unique in a nest.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the egg, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"nest_uuid": schema.StringAttribute{
				Description: "UUID of the nest the egg belongs to. Changing it moves the egg.",
				Required:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"egg_json": schema.StringAttribute{
				Description: "The egg as JSON, in the format Calagopus exports or a Pterodactyl egg, " +
					"such as file(\"egg-paper.json\"). Variables in the file are added or updated; " +
					"variables removed from the file stay in the panel.",
				Optional:   true,
				Validators: []validator.String{jsonObjectValidator{}},
			},
			"repository_uuid": schema.StringAttribute{
				Description: "UUID of the egg repository to install the egg from. Set repository_path with it.",
				Optional:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"repository_path": schema.StringAttribute{
				Description: "Path of the egg file in the repository, as the panel lists it. If the panel has " +
					"not seen the file yet, the provider syncs the repository once.",
				Optional: true,
			},
			"follow_repository": schema.BoolAttribute{
				Description: "Whether apply updates the egg when the repository egg changes, after the " +
					"repository is synced. Default: true.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"repository_hash": str("Hash of the repository egg version the egg was installed from."),
			"name":            str("Name of the egg, from the egg file."),
			"author":          str("Author of the egg."),
			"description":     str("Description of the egg."),
			"docker_images": schema.MapAttribute{
				Description: "Docker images servers can use, keyed by display name. Pass one to calagopus_server.",
				Computed:    true,
				ElementType: types.StringType,
			},
			"startup_commands": schema.MapAttribute{
				Description: "Startup commands, keyed by display name. Pass one to calagopus_server.",
				Computed:    true,
				ElementType: types.StringType,
			},
			"variables": schema.ListNestedAttribute{
				Description: "Variables of the egg.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"env_variable":  str("Environment variable name."),
					"name":          str("Display name."),
					"description":   str("Description."),
					"default_value": str("Default value."),
					"user_viewable": schema.BoolAttribute{Description: "Whether users can see it.", Computed: true},
					"user_editable": schema.BoolAttribute{Description: "Whether users can change it.", Computed: true},
					"secret":        schema.BoolAttribute{Description: "Whether the value is hidden.", Computed: true},
					"rules": schema.ListAttribute{
						Description: "Validation rules.", Computed: true, ElementType: types.StringType,
					},
				}},
			},
			"created": schema.StringAttribute{
				Description:   "Time the egg was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *eggResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("egg_json"), path.MatchRoot("repository_uuid")),
		resourcevalidator.RequiredTogether(path.MatchRoot("repository_uuid"), path.MatchRoot("repository_path")),
	}
}

func (r *eggResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func (m *eggModel) markComputedUnknown() {
	m.RepositoryHash = types.StringUnknown()
	m.Name = types.StringUnknown()
	m.Author = types.StringUnknown()
	m.Description = types.StringUnknown()
	m.DockerImages = types.MapUnknown(types.StringType)
	m.StartupCommands = types.MapUnknown(types.StringType)
	m.Variables = types.ListUnknown(eggVariableType)
}

// ModifyPlan plans an update when a repository egg has a newer version than the
// one installed, or when the egg was changed in the panel.
func (r *eggResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var plan, state eggModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !plan.fromRepository() || !plan.FollowRepository.ValueBool() {
		return
	}
	latest, diags := getPrivateString(ctx, req.Private, eggLatestKey)
	resp.Diagnostics.Append(diags...)
	outdated := state.RepositoryHash.IsNull() ||
		(latest != "" && state.RepositoryHash.ValueString() != latest)
	if outdated {
		plan.markComputedUnknown()
		resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
	}
}

// refresh reads the egg and its export into m. stored is the fingerprint saved
// after the last apply, or nil. It returns the new fingerprint and whether the
// egg differs from the stored one.
func (r *eggResource) refresh(ctx context.Context, m *eggModel, stored string) (fp string, drift bool, latest string, err error) {
	nest, id := m.NestUUID.ValueString(), m.ID.ValueString()
	egg, err := r.client.GetEgg(ctx, nest, id)
	if err != nil {
		return "", false, "", err
	}
	exported, err := r.client.ExportEgg(ctx, nest, id)
	if err != nil {
		return "", false, "", err
	}
	fp, err = fingerprint(exported)
	if err != nil {
		return "", false, "", fmt.Errorf("read exported egg: %w", err)
	}
	drift = stored != "" && stored != fp

	m.ID = types.StringValue(egg.UUID)
	m.Name = types.StringValue(egg.Name)
	m.Author = types.StringValue(egg.Author)
	m.Description = types.StringPointerValue(egg.Description)
	m.Created = formatTime(egg.Created)
	var diags diag.Diagnostics
	m.DockerImages, diags = types.MapValueFrom(ctx, types.StringType, nonNilMap(egg.DockerImages))
	if diags.HasError() {
		return "", false, "", errors.New("convert docker_images")
	}
	m.StartupCommands, diags = types.MapValueFrom(ctx, types.StringType, nonNilMap(egg.StartupCommands))
	if diags.HasError() {
		return "", false, "", errors.New("convert startup_commands")
	}
	if m.Variables, err = exportedVariables(exported); err != nil {
		return "", false, "", err
	}

	// After an import neither source is known: take it from the panel.
	if m.EggJSON.IsNull() && m.RepositoryUUID.IsNull() {
		if egg.EggRepositoryEgg != nil {
			m.RepositoryUUID = types.StringValue(egg.EggRepositoryEgg.EggRepository.UUID)
			m.RepositoryPath = types.StringValue(egg.EggRepositoryEgg.Path)
		} else {
			m.EggJSON = types.StringValue(prettyJSON(exported))
		}
	}
	if m.FollowRepository.IsNull() {
		m.FollowRepository = types.BoolValue(true)
	}

	m.RepositoryHash = types.StringNull()
	if m.fromRepository() {
		m.RepositoryHash = types.StringPointerValue(egg.EggRepositoryEggHash)
		if egg.EggRepositoryEgg != nil {
			latest = egg.EggRepositoryEgg.Hash
		}
	}
	if drift {
		// Show the change in the plan: the panel's version of the egg for an egg
		// file, and no installed version for a repository egg.
		if m.fromRepository() {
			m.RepositoryHash = types.StringNull()
		} else {
			m.EggJSON = types.StringValue(prettyJSON(exported))
		}
	}
	return fp, drift, latest, nil
}

func nonNilMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func prettyJSON(doc json.RawMessage) string {
	var b bytes.Buffer
	if err := json.Indent(&b, doc, "", "  "); err != nil {
		return string(doc)
	}
	return b.String()
}

func exportedVariables(exported json.RawMessage) (types.List, error) {
	var doc struct {
		Variables []client.ExportedEggVariable `json:"variables"`
	}
	if err := json.Unmarshal(exported, &doc); err != nil {
		return types.ListNull(eggVariableType), fmt.Errorf("read exported egg variables: %w", err)
	}
	items := make([]attr.Value, 0, len(doc.Variables))
	for _, v := range doc.Variables {
		rules := make([]attr.Value, 0, len(v.Rules))
		for _, rule := range v.Rules {
			rules = append(rules, types.StringValue(rule))
		}
		obj, diags := types.ObjectValue(eggVariableType.AttrTypes, map[string]attr.Value{
			"env_variable":  types.StringValue(v.EnvVariable),
			"name":          types.StringValue(v.Name),
			"description":   types.StringPointerValue(v.Description),
			"default_value": types.StringPointerValue(v.DefaultValue),
			"user_viewable": types.BoolValue(v.UserViewable),
			"user_editable": types.BoolValue(v.UserEditable),
			"secret":        types.BoolValue(v.Secret),
			"rules":         types.ListValueMust(types.StringType, rules),
		})
		if diags.HasError() {
			return types.ListNull(eggVariableType), errors.New("convert egg variables")
		}
		items = append(items, obj)
	}
	list, diags := types.ListValue(eggVariableType, items)
	if diags.HasError() {
		return types.ListNull(eggVariableType), errors.New("convert egg variables")
	}
	return list, nil
}

// privateSetter is the part of resp.Private the resource writes to.
type privateSetter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

type privateGetter interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

// Private state values must be JSON, so strings are stored as JSON strings.

func setPrivateString(ctx context.Context, p privateSetter, key, value string) diag.Diagnostics {
	b, _ := json.Marshal(value)
	return p.SetKey(ctx, key, b)
}

func getPrivateString(ctx context.Context, p privateGetter, key string) (string, diag.Diagnostics) {
	b, diags := p.GetKey(ctx, key)
	var s string
	if len(b) > 0 {
		_ = json.Unmarshal(b, &s)
	}
	return s, diags
}

// readAfterApply reads the egg back after a change and saves its fingerprint.
func (r *eggResource) readAfterApply(ctx context.Context, m *eggModel, private privateSetter) diag.Diagnostics {
	var diags diag.Diagnostics
	fp, _, latest, err := r.refresh(ctx, m, "")
	if err != nil {
		diags.AddError("Failed to read egg", err.Error())
		return diags
	}
	diags.Append(setPrivateString(ctx, private, eggFingerprintKey, fp)...)
	diags.Append(setPrivateString(ctx, private, eggLatestKey, latest)...)
	return diags
}

// repositoryEgg finds the egg at path in the repository, syncing the repository
// once if the panel does not list it yet.
func (r *eggResource) repositoryEgg(ctx context.Context, repository, path string) (*client.RepositoryEgg, error) {
	egg, err := r.client.FindRepositoryEgg(ctx, repository, path)
	if !errors.Is(err, client.ErrNotFound) {
		return egg, err
	}
	if _, err := r.client.SyncEggRepository(ctx, repository); err != nil {
		return nil, fmt.Errorf("sync egg repository: %w", err)
	}
	egg, err = r.client.FindRepositoryEgg(ctx, repository, path)
	if errors.Is(err, client.ErrNotFound) {
		return nil, fmt.Errorf("the repository has no egg at %q, even after a sync. Check repository_path "+
			"against the list of eggs of the repository in the panel", path)
	}
	return egg, err
}

func eggJSONName(doc string) string {
	var v struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal([]byte(doc), &v)
	return v.Name
}

func (r *eggResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan eggModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	nest := plan.NestUUID.ValueString()

	var egg *client.Egg
	if plan.fromRepository() {
		repo := plan.RepositoryUUID.ValueString()
		src, err := r.repositoryEgg(ctx, repo, plan.RepositoryPath.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("repository_path"), "Failed to find repository egg", err.Error())
			return
		}
		e, created, err := r.client.InstallRepositoryEgg(ctx, repo, src.UUID, nest)
		if err != nil {
			resp.Diagnostics.AddError("Failed to install egg", err.Error())
			return
		}
		if !created {
			resp.Diagnostics.AddError("Egg already exists", fmt.Sprintf(
				"The nest already has an egg named %q. To manage it with Terraform, import it:\n\n"+
					"  terraform import <address> %s/%s", e.Name, nest, e.UUID))
			return
		}
		egg = e
	} else {
		e, err := r.client.ImportEgg(ctx, nest, json.RawMessage(plan.EggJSON.ValueString()))
		if client.IsConflict(err) {
			name := eggJSONName(plan.EggJSON.ValueString())
			resp.Diagnostics.AddAttributeError(path.Root("egg_json"), "Egg already exists", fmt.Sprintf(
				"The nest already has an egg named %q. To manage it with Terraform, import it:\n\n"+
					"  terraform import <address> %s/%s\n\n%s", name, nest, name, err))
			return
		}
		if err != nil {
			resp.Diagnostics.AddError("Failed to create egg", err.Error())
			return
		}
		egg = e
	}

	plan.ID = types.StringValue(egg.UUID)
	// Save the IDs first, so a failed read does not lose the egg.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), egg.UUID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("nest_uuid"), nest)...)
	resp.Diagnostics.Append(r.readAfterApply(ctx, &plan, resp.Private)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *eggResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state eggModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	stored, diags := getPrivateString(ctx, req.Private, eggFingerprintKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	fp, _, latest, err := r.refresh(ctx, &state, stored)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read egg", err.Error())
		return
	}
	if stored == "" {
		// First read after an import: take the panel's egg as it is.
		resp.Diagnostics.Append(setPrivateString(ctx, resp.Private, eggFingerprintKey, fp)...)
	}
	resp.Diagnostics.Append(setPrivateString(ctx, resp.Private, eggLatestKey, latest)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *eggResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state eggModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	nest := plan.NestUUID.ValueString()

	if !plan.NestUUID.Equal(state.NestUUID) {
		if err := r.client.MoveEgg(ctx, state.NestUUID.ValueString(), id, nest); err != nil {
			resp.Diagnostics.AddError("Failed to move egg", err.Error())
			return
		}
	}

	var err error
	switch {
	case !plan.fromRepository():
		if state.fromRepository() {
			err = r.client.LinkEgg(ctx, nest, id, nil)
		}
		if err == nil && !plan.EggJSON.Equal(state.EggJSON) {
			err = r.client.UpdateEggFromJSON(ctx, nest, id, json.RawMessage(plan.EggJSON.ValueString()))
		}
	case !state.fromRepository() || !plan.RepositoryUUID.Equal(state.RepositoryUUID) ||
		!plan.RepositoryPath.Equal(state.RepositoryPath):
		var src *client.RepositoryEgg
		src, err = r.repositoryEgg(ctx, plan.RepositoryUUID.ValueString(), plan.RepositoryPath.ValueString())
		if err == nil {
			err = r.client.LinkEgg(ctx, nest, id, &src.UUID)
		}
		if err == nil {
			err = r.client.UpdateEggFromRepository(ctx, nest, id)
		}
	case plan.RepositoryHash.IsUnknown():
		err = r.client.UpdateEggFromRepository(ctx, nest, id)
	}
	if client.IsConflict(err) {
		resp.Diagnostics.AddError("Egg name already in use",
			"Another egg in the nest has the name in the egg file.\n\n"+err.Error())
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to update egg", err.Error())
		return
	}

	resp.Diagnostics.Append(r.readAfterApply(ctx, &plan, resp.Private)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *eggResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state eggModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteEgg(ctx, state.NestUUID.ValueString(), state.ID.ValueString())
	switch {
	case err == nil, client.IsNotFound(err):
	case client.IsConflict(err):
		resp.Diagnostics.AddError("Egg still used by servers",
			"The panel does not delete an egg that servers use. Delete the servers or change their egg first.\n\n"+
				err.Error())
	default:
		resp.Diagnostics.AddError("Failed to delete egg", err.Error())
	}
}

// ImportState takes "<nest UUID or name>/<egg UUID or name>".
func (r *eggResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	nestID, eggID, ok := strings.Cut(req.ID, "/")
	if !ok || nestID == "" || eggID == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected <nest UUID or name>/<egg UUID or name>, got %q.", req.ID))
		return
	}
	nest, diags := resolveImportID(ctx, nestID, "nest", r.client.FindNestByName,
		func(n *client.Nest) string { return n.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	find := func(ctx context.Context, name string) (*client.Egg, error) {
		return r.client.FindEggByName(ctx, nest, name)
	}
	egg, diags := resolveImportID(ctx, eggID, "egg", find, func(e *client.Egg) string { return e.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), egg)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("nest_uuid"), nest)...)
}
