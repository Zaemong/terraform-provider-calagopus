package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                   = (*eggConfigurationResource)(nil)
	_ resource.ResourceWithConfigure      = (*eggConfigurationResource)(nil)
	_ resource.ResourceWithImportState    = (*eggConfigurationResource)(nil)
	_ resource.ResourceWithValidateConfig = (*eggConfigurationResource)(nil)
)

// Defaults of the panel's egg configuration form
// (frontend/src/pages/admin/egg-configurations/eggConfigurationFormValues.tsx).
const (
	defaultEggConfigPortStart = 1
	defaultEggConfigPortEnd   = 65535
)

var allocationModes = []string{"random", "range", "add_primary", "subtract_primary", "multiply_primary", "divide_primary"}

func newEggConfigurationResource() resource.Resource {
	return &eggConfigurationResource{}
}

type eggConfigurationResource struct {
	client *client.Client
}

type eggConfigurationModel struct {
	ID                types.String               `tfsdk:"id"`
	Name              types.String               `tfsdk:"name"`
	Description       types.String               `tfsdk:"description"`
	Order             types.Int64                `tfsdk:"order"`
	MatcherJSON       types.String               `tfsdk:"matcher_json"`
	ConfigAllocations *eggConfigAllocationsModel `tfsdk:"config_allocations"`
	ConfigStartup     *eggConfigStartupModel     `tfsdk:"config_startup"`
	ConfigRoutes      *eggConfigRoutesModel      `tfsdk:"config_routes"`
	ConfigFeatures    *eggConfigFeaturesModel    `tfsdk:"config_features"`
	Created           types.String               `tfsdk:"created"`
}

type eggConfigAllocationsModel struct {
	UserSelfAssign *eggConfigSelfAssignModel `tfsdk:"user_self_assign"`
	Deployment     *eggConfigDeploymentModel `tfsdk:"deployment"`
}

type eggConfigSelfAssignModel struct {
	Enabled                  types.Bool  `tfsdk:"enabled"`
	RequirePrimaryAllocation types.Bool  `tfsdk:"require_primary_allocation"`
	StartPort                types.Int64 `tfsdk:"start_port"`
	EndPort                  types.Int64 `tfsdk:"end_port"`
}

type eggConfigDeploymentModel struct {
	Dedicated  types.Bool                 `tfsdk:"dedicated"`
	Primary    *eggConfigPrimaryModel     `tfsdk:"primary"`
	Additional []eggConfigAdditionalModel `tfsdk:"additional"`
}

type eggConfigPrimaryModel struct {
	StartPort        types.Int64  `tfsdk:"start_port"`
	EndPort          types.Int64  `tfsdk:"end_port"`
	AssignToVariable types.String `tfsdk:"assign_to_variable"`
}

type eggConfigAdditionalModel struct {
	Type             types.String  `tfsdk:"type"`
	StartPort        types.Int64   `tfsdk:"start_port"`
	EndPort          types.Int64   `tfsdk:"end_port"`
	Value            types.Float64 `tfsdk:"value"`
	AssignToVariable types.String  `tfsdk:"assign_to_variable"`
}

type eggConfigStartupModel struct {
	AllowCustomStartupCommand types.Bool `tfsdk:"allow_custom_startup_command"`
}

type eggConfigRoutesModel struct {
	Order []eggConfigRouteModel `tfsdk:"order"`
}

type eggConfigRouteModel struct {
	Type             types.String `tfsdk:"type"`
	Path             types.String `tfsdk:"path"`
	Icon             types.String `tfsdk:"icon"`
	Name             types.String `tfsdk:"name"`
	NameTranslations types.Map    `tfsdk:"name_translations"`
	Destination      types.String `tfsdk:"destination"`
}

type eggConfigFeaturesModel struct {
	Firewall       types.Bool `tfsdk:"firewall"`
	PrivateNetwork types.Bool `tfsdk:"private_network"`
}

var (
	eggConfigSelfAssignType = map[string]attr.Type{
		"enabled": types.BoolType, "require_primary_allocation": types.BoolType,
		"start_port": types.Int64Type, "end_port": types.Int64Type,
	}
	eggConfigPrimaryType = map[string]attr.Type{
		"start_port": types.Int64Type, "end_port": types.Int64Type, "assign_to_variable": types.StringType,
	}
	eggConfigAdditionalType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"type": types.StringType, "start_port": types.Int64Type, "end_port": types.Int64Type,
		"value": types.Float64Type, "assign_to_variable": types.StringType,
	}}
	eggConfigDeploymentType = map[string]attr.Type{
		"dedicated":  types.BoolType,
		"primary":    types.ObjectType{AttrTypes: eggConfigPrimaryType},
		"additional": types.ListType{ElemType: eggConfigAdditionalType},
	}
)

func (r *eggConfigurationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_egg_configuration"
}

func portAttr(desc string, def int64) schema.Int64Attribute {
	return int64Default(fmt.Sprintf("%s Default: %d.", desc, def), def, int64validator.Between(1, 65535))
}

func optPortAttr(desc string) schema.Int64Attribute {
	return schema.Int64Attribute{Description: desc, Optional: true, Validators: []validator.Int64{int64validator.Between(1, 65535)}}
}

func assignToVariableAttr(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: desc, Optional: true,
		Validators: []validator.String{stringvalidator.LengthBetween(1, 255)},
	}
}

func iconAttr() schema.StringAttribute {
	return schema.StringAttribute{
		Description: "Icon, as an identifier such as fontawesome:solid:house.",
		Optional:    true,
		Validators: []validator.String{
			stringvalidator.LengthBetween(1, 128),
			stringvalidator.RegexMatches(iconRegexp, "must be an icon identifier like fontawesome:solid:house"),
		},
	}
}

func (r *eggConfigurationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	selfAssignDefault := types.ObjectValueMust(eggConfigSelfAssignType, map[string]attr.Value{
		"enabled": types.BoolValue(false), "require_primary_allocation": types.BoolValue(true),
		"start_port": types.Int64Value(defaultEggConfigPortStart), "end_port": types.Int64Value(defaultEggConfigPortEnd),
	})
	noAdditional := types.ListValueMust(eggConfigAdditionalType, []attr.Value{})
	deploymentDefault := types.ObjectValueMust(eggConfigDeploymentType, map[string]attr.Value{
		"dedicated": types.BoolValue(false), "primary": types.ObjectNull(eggConfigPrimaryType), "additional": noAdditional,
	})
	resp.Schema = schema.Schema{
		Description: "An egg configuration sets allocation, startup, route and feature options for the servers " +
			"its matcher selects (by egg, nest, node and location). For each server the panel merges every " +
			"matching configuration in order (order, then creation time): a later configuration's section " +
			"replaces an earlier one's, and config_features merges per field. A section left out keeps the " +
			"value of earlier configurations. Names are unique.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the egg configuration, chosen by the panel.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Name. Must be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				Description: "Description.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"order": int64Default("Position in the merge: configurations with a higher order apply later and win. "+
				"Default: 0.", 0, int64validator.Between(0, math.MaxInt16)),
			"matcher_json": schema.StringAttribute{
				Description: "Which servers the configuration applies to, as JSON written with jsonencode. A matcher " +
					"has a type: all, never, and or or (with matchers, a list of matchers), not (with matcher), or " +
					"eggs, nests, nodes, locations (with a list of up to 100 UUIDs under the same key), such as " +
					"{type = \"eggs\", eggs = [calagopus_egg.x.id]}. and, or and not nest at most 3 deep.",
				Required:   true,
				Validators: []validator.String{matcherValidator{}},
			},
			"config_allocations": schema.SingleNestedAttribute{
				Description: "Allocation options. Leave out to keep those of earlier configurations.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"user_self_assign": schema.SingleNestedAttribute{
						Description: "Whether users may add allocations to their servers themselves, and from which ports.",
						Optional:    true, Computed: true,
						Default: objectdefault.StaticValue(selfAssignDefault),
						Attributes: map[string]schema.Attribute{
							"enabled": boolDefault("Whether users may add allocations. Default: false.", false),
							"require_primary_allocation": boolDefault("Whether a server must keep a primary allocation. "+
								"Default: true.", true),
							"start_port": portAttr("First port users may pick.", defaultEggConfigPortStart),
							"end_port":   portAttr("Last port users may pick. Must be above start_port.", defaultEggConfigPortEnd),
						},
					},
					"deployment": schema.SingleNestedAttribute{
						Description: "Which allocations a server gets when it is created by deployment.",
						Optional:    true, Computed: true,
						Default: objectdefault.StaticValue(deploymentDefault),
						Attributes: map[string]schema.Attribute{
							"dedicated": boolDefault("Whether the server needs an IP address of its own. Default: false.", false),
							"primary": schema.SingleNestedAttribute{
								Description: "Port range of the primary allocation. Default: none (any port).",
								Optional:    true,
								Attributes: map[string]schema.Attribute{
									"start_port":         portAttr("First port.", defaultEggConfigPortStart),
									"end_port":           portAttr("Last port, at least start_port.", defaultEggConfigPortEnd),
									"assign_to_variable": assignToVariableAttr("Egg variable that gets the port, such as SERVER_PORT."),
								},
							},
							"additional": schema.ListNestedAttribute{
								Description: "Further allocations. Default: none.",
								Optional:    true, Computed: true,
								Default: listdefault.StaticValue(noAdditional),
								NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
									"type": schema.StringAttribute{
										Description: "How the port is picked: random, range (start_port to end_port), " +
											"or add_primary, subtract_primary, multiply_primary, divide_primary " +
											"(the primary port with value applied).",
										Required:   true,
										Validators: []validator.String{stringvalidator.OneOf(allocationModes...)},
									},
									"start_port": optPortAttr("First port, for range."),
									"end_port":   optPortAttr("Last port, for range."),
									"value": schema.Float64Attribute{
										Description: "Operand, for add_primary and subtract_primary a whole number from 0 " +
											"to 65535, for multiply_primary and divide_primary any number.",
										Optional: true,
									},
									"assign_to_variable": assignToVariableAttr("Egg variable that gets the port."),
								}},
							},
						},
					},
				},
			},
			"config_startup": schema.SingleNestedAttribute{
				Description: "Startup options. Leave out to keep those of earlier configurations.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"allow_custom_startup_command": boolDefault("Whether users may write their own startup "+
						"command instead of picking one of the egg's. Default: false.", false),
				},
			},
			"config_routes": schema.SingleNestedAttribute{
				Description: "Order of the pages in the server sidebar. Leave out to keep that of earlier configurations.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"order": schema.ListNestedAttribute{
						Description: "Sidebar items, at most 100. Pages left out are hidden.",
						Required:    true,
						Validators:  []validator.List{listvalidator.SizeAtMost(100)},
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"type": schema.StringAttribute{
								Description: "route (a page, with path), divider (with an optional name) or redirect " +
									"(a link, with name and destination).",
								Required:   true,
								Validators: []validator.String{stringvalidator.OneOf("route", "divider", "redirect")},
							},
							"path": schema.StringAttribute{
								Description: "Path of the page, for route, such as /files.",
								Optional:    true,
							},
							"icon": iconAttr(),
							"name": schema.StringAttribute{
								Description: "Label, for divider and redirect.",
								Optional:    true,
							},
							"name_translations": schema.MapAttribute{
								Description: "Label per language code, for divider and redirect.",
								Optional:    true,
								ElementType: types.StringType,
							},
							"destination": schema.StringAttribute{
								Description: "URL of the link, for redirect.",
								Optional:    true,
							},
						}},
					},
				},
			},
			"config_features": schema.SingleNestedAttribute{
				Description: "Server features. Unlike the other sections this one merges per field: a field left " +
					"out keeps the value of earlier configurations. A feature is on when no configuration sets it.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"firewall": schema.BoolAttribute{
						Description: "Whether servers may use the firewall.",
						Optional:    true,
					},
					"private_network": schema.BoolAttribute{
						Description: "Whether servers may use the private network.",
						Optional:    true,
					},
				},
			},
			"created": schema.StringAttribute{
				Description:   "Time the egg configuration was created, in RFC 3339 format.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// ValidateConfig checks the port ranges and the fields of each allocation mode
// and route item, which the panel would otherwise refuse or drop.
func (r *eggConfigurationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg eggConfigurationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	known := func(vs ...interface{ IsUnknown() bool }) bool {
		for _, v := range vs {
			if v.IsUnknown() {
				return false
			}
		}
		return true
	}
	if a := cfg.ConfigAllocations; a != nil {
		base := path.Root("config_allocations")
		if s := a.UserSelfAssign; s != nil && known(s.StartPort, s.EndPort) && !s.StartPort.IsNull() && !s.EndPort.IsNull() &&
			s.StartPort.ValueInt64() >= s.EndPort.ValueInt64() {
			resp.Diagnostics.AddAttributeError(base.AtName("user_self_assign").AtName("end_port"), "Invalid port range",
				"end_port must be above start_port.")
		}
		if d := a.Deployment; d != nil {
			if p := d.Primary; p != nil && known(p.StartPort, p.EndPort) && !p.StartPort.IsNull() && !p.EndPort.IsNull() &&
				p.StartPort.ValueInt64() > p.EndPort.ValueInt64() {
				resp.Diagnostics.AddAttributeError(base.AtName("deployment").AtName("primary").AtName("end_port"),
					"Invalid port range", "end_port must be at least start_port.")
			}
			for i, ad := range d.Additional {
				validateAllocationMode(ad, base.AtName("deployment").AtName("additional").AtListIndex(i), &resp.Diagnostics)
			}
		}
	}
	if rt := cfg.ConfigRoutes; rt != nil {
		for i, item := range rt.Order {
			validateRouteItem(item, path.Root("config_routes").AtName("order").AtListIndex(i), &resp.Diagnostics)
		}
	}
}

func validateAllocationMode(m eggConfigAdditionalModel, at path.Path, diags *diag.Diagnostics) {
	if m.Type.IsUnknown() || m.Type.IsNull() {
		return
	}
	typ := m.Type.ValueString()
	set := func(v interface{ IsNull() bool }) bool { return !v.IsNull() }
	switch typ {
	case "random":
		if set(m.StartPort) || set(m.EndPort) || set(m.Value) {
			diags.AddAttributeError(at, "Unused fields", "type = \"random\" takes no start_port, end_port or value.")
		}
	case "range":
		if !set(m.StartPort) || !set(m.EndPort) || set(m.Value) {
			diags.AddAttributeError(at, "Invalid range", "type = \"range\" needs start_port and end_port, and no value.")
			return
		}
		if !m.StartPort.IsUnknown() && !m.EndPort.IsUnknown() && m.StartPort.ValueInt64() > m.EndPort.ValueInt64() {
			diags.AddAttributeError(at.AtName("end_port"), "Invalid port range", "end_port must be at least start_port.")
		}
	default:
		if !set(m.Value) || set(m.StartPort) || set(m.EndPort) {
			diags.AddAttributeError(at, "Invalid mode", fmt.Sprintf("type = %q needs value, and no start_port or end_port.", typ))
			return
		}
		if (typ == "add_primary" || typ == "subtract_primary") && !m.Value.IsUnknown() {
			v := m.Value.ValueFloat64()
			if v != math.Trunc(v) || v < 0 || v > 65535 {
				diags.AddAttributeError(at.AtName("value"), "Invalid value",
					fmt.Sprintf("type = %q needs a whole number from 0 to 65535.", typ))
			}
		}
	}
}

func validateRouteItem(m eggConfigRouteModel, at path.Path, diags *diag.Diagnostics) {
	if m.Type.IsUnknown() || m.Type.IsNull() {
		return
	}
	set := func(v interface{ IsNull() bool }) bool { return !v.IsNull() }
	var need, deny []string
	have := map[string]bool{
		"path": set(m.Path), "icon": set(m.Icon), "name": set(m.Name),
		"name_translations": set(m.NameTranslations), "destination": set(m.Destination),
	}
	switch m.Type.ValueString() {
	case "route":
		need, deny = []string{"path"}, []string{"name", "name_translations", "destination"}
	case "divider":
		deny = []string{"path", "icon", "destination"}
	case "redirect":
		need, deny = []string{"name", "destination"}, []string{"path"}
	}
	for _, k := range need {
		if !have[k] {
			diags.AddAttributeError(at.AtName(k), "Missing route field",
				fmt.Sprintf("type = %q needs %s.", m.Type.ValueString(), k))
		}
	}
	for _, k := range deny {
		if have[k] {
			diags.AddAttributeError(at.AtName(k), "Unused route field",
				fmt.Sprintf("type = %q takes no %s.", m.Type.ValueString(), k))
		}
	}
}

func (r *eggConfigurationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func int64Ptr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	i := v.ValueInt64()
	return &i
}

func (m *eggConfigurationModel) request(ctx context.Context) (client.EggConfigurationRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	matcher, err := normalizeMatcher(m.MatcherJSON.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("matcher_json"), "Invalid matcher", err.Error())
	}
	req := client.EggConfigurationRequest{
		Name:        m.Name.ValueString(),
		Description: stringPtr(m.Description),
		Order:       m.Order.ValueInt64(),
		Matcher:     json.RawMessage(matcher),
	}
	if a := m.ConfigAllocations; a != nil {
		out := &client.EggConfigAllocations{Deployment: client.EggConfigDeployment{Additional: []client.EggConfigAdditionalAllocation{}}}
		if s := a.UserSelfAssign; s != nil {
			out.UserSelfAssign = client.EggConfigUserSelfAssign{
				Enabled: s.Enabled.ValueBool(), RequirePrimaryAllocation: s.RequirePrimaryAllocation.ValueBool(),
				StartPort: s.StartPort.ValueInt64(), EndPort: s.EndPort.ValueInt64(),
			}
		}
		if d := a.Deployment; d != nil {
			out.Deployment.Dedicated = d.Dedicated.ValueBool()
			if p := d.Primary; p != nil {
				out.Deployment.Primary = &client.EggConfigPrimaryAllocation{
					StartPort: p.StartPort.ValueInt64(), EndPort: p.EndPort.ValueInt64(),
					AssignToVariable: stringPtr(p.AssignToVariable),
				}
			}
			for _, ad := range d.Additional {
				mode := client.EggConfigAllocationMode{Type: ad.Type.ValueString(),
					StartPort: int64Ptr(ad.StartPort), EndPort: int64Ptr(ad.EndPort)}
				if !ad.Value.IsNull() && !ad.Value.IsUnknown() {
					v := ad.Value.ValueFloat64()
					mode.Value = &v
				}
				out.Deployment.Additional = append(out.Deployment.Additional, client.EggConfigAdditionalAllocation{
					Mode: mode, AssignToVariable: stringPtr(ad.AssignToVariable),
				})
			}
		}
		req.ConfigAllocations = out
	}
	if s := m.ConfigStartup; s != nil {
		req.ConfigStartup = &client.EggConfigStartup{AllowCustomStartupCommand: s.AllowCustomStartupCommand.ValueBool()}
	}
	if rt := m.ConfigRoutes; rt != nil {
		out := &client.EggConfigRoutes{Order: []client.EggConfigRouteItem{}}
		for _, it := range rt.Order {
			tr, d := stringMap(ctx, it.NameTranslations)
			diags.Append(d...)
			out.Order = append(out.Order, client.EggConfigRouteItem{
				Type: it.Type.ValueString(), Path: stringPtr(it.Path), Icon: stringPtr(it.Icon),
				Name: stringPtr(it.Name), NameTranslations: tr, Destination: stringPtr(it.Destination),
			})
		}
		req.ConfigRoutes = out
	}
	if f := m.ConfigFeatures; f != nil {
		req.ConfigFeatures = &client.EggConfigFeatures{Firewall: f.Firewall.ValueBoolPointer(), PrivateNetwork: f.PrivateNetwork.ValueBoolPointer()}
	}
	return req, diags
}

// fromAPI copies a panel response into m. matcher_json keeps the configured
// text while it means the same matcher, and empty name_translations stay null
// when they were not configured.
func (m *eggConfigurationModel) fromAPI(ctx context.Context, e *client.EggConfiguration) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(e.UUID)
	m.Name = types.StringValue(e.Name)
	m.Description = types.StringPointerValue(e.Description)
	m.Order = types.Int64Value(e.Order)
	m.Created = formatTime(e.Created)

	panel, err := normalizeMatcher(string(e.Matcher))
	if err != nil {
		diags.AddError("Failed to decode matcher", fmt.Sprintf("The panel returned matcher %s: %s", e.Matcher, err))
		return diags
	}
	if prior, err := normalizeMatcher(m.MatcherJSON.ValueString()); m.MatcherJSON.IsNull() || m.MatcherJSON.IsUnknown() ||
		err != nil || prior != panel {
		m.MatcherJSON = types.StringValue(panel)
	}

	m.ConfigAllocations = nil
	if a := e.ConfigAllocations; a != nil {
		s := a.UserSelfAssign
		d := a.Deployment
		out := &eggConfigAllocationsModel{
			UserSelfAssign: &eggConfigSelfAssignModel{
				Enabled: types.BoolValue(s.Enabled), RequirePrimaryAllocation: types.BoolValue(s.RequirePrimaryAllocation),
				StartPort: types.Int64Value(s.StartPort), EndPort: types.Int64Value(s.EndPort),
			},
			Deployment: &eggConfigDeploymentModel{Dedicated: types.BoolValue(d.Dedicated), Additional: []eggConfigAdditionalModel{}},
		}
		if p := d.Primary; p != nil {
			out.Deployment.Primary = &eggConfigPrimaryModel{
				StartPort: types.Int64Value(p.StartPort), EndPort: types.Int64Value(p.EndPort),
				AssignToVariable: types.StringPointerValue(p.AssignToVariable),
			}
		}
		for _, ad := range d.Additional {
			out.Deployment.Additional = append(out.Deployment.Additional, eggConfigAdditionalModel{
				Type:      types.StringValue(ad.Mode.Type),
				StartPort: types.Int64PointerValue(ad.Mode.StartPort), EndPort: types.Int64PointerValue(ad.Mode.EndPort),
				Value: types.Float64PointerValue(ad.Mode.Value), AssignToVariable: types.StringPointerValue(ad.AssignToVariable),
			})
		}
		m.ConfigAllocations = out
	}

	m.ConfigStartup = nil
	if s := e.ConfigStartup; s != nil {
		m.ConfigStartup = &eggConfigStartupModel{AllowCustomStartupCommand: types.BoolValue(s.AllowCustomStartupCommand)}
	}

	var prior []eggConfigRouteModel
	if m.ConfigRoutes != nil {
		prior = m.ConfigRoutes.Order
	}
	m.ConfigRoutes = nil
	if rt := e.ConfigRoutes; rt != nil {
		out := &eggConfigRoutesModel{Order: []eggConfigRouteModel{}}
		for i, it := range rt.Order {
			tr := types.MapNull(types.StringType)
			priorSet := i < len(prior) && !prior[i].NameTranslations.IsNull()
			if len(it.NameTranslations) > 0 || (priorSet && it.Type != "route") {
				var d diag.Diagnostics
				tr, d = types.MapValueFrom(ctx, types.StringType, nonNilMap(it.NameTranslations))
				diags.Append(d...)
			}
			out.Order = append(out.Order, eggConfigRouteModel{
				Type: types.StringValue(it.Type), Path: types.StringPointerValue(it.Path),
				Icon: types.StringPointerValue(it.Icon), Name: types.StringPointerValue(it.Name),
				NameTranslations: tr, Destination: types.StringPointerValue(it.Destination),
			})
		}
		m.ConfigRoutes = out
	}

	m.ConfigFeatures = nil
	if f := e.ConfigFeatures; f != nil {
		m.ConfigFeatures = &eggConfigFeaturesModel{
			Firewall: types.BoolPointerValue(f.Firewall), PrivateNetwork: types.BoolPointerValue(f.PrivateNetwork),
		}
	}
	return diags
}

func (r *eggConfigurationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan eggConfigurationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := plan.request(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := r.client.CreateEggConfiguration(ctx, body)
	if client.IsConflict(err) {
		summary, detail := existsError("egg configuration", body.Name, err)
		resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create egg configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, e)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *eggConfigurationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state eggConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := r.client.GetEggConfiguration(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read egg configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(state.fromAPI(ctx, e)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *eggConfigurationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state eggConfigurationModel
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
	id := state.ID.ValueString()
	if err := r.client.UpdateEggConfiguration(ctx, id, body); err != nil {
		if client.IsConflict(err) {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Egg configuration name already in use",
				fmt.Sprintf("Another egg configuration is named %q.\n\n%s", body.Name, err))
			return
		}
		resp.Diagnostics.AddError("Failed to update egg configuration", err.Error())
		return
	}
	e, err := r.client.GetEggConfiguration(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read egg configuration after update", err.Error())
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, e)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *eggConfigurationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state eggConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteEggConfiguration(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete egg configuration", err.Error())
	}
}

// ImportState accepts a UUID or a name.
func (r *eggConfigurationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := resolveImportID(ctx, req.ID, "egg configuration", r.client.FindEggConfigurationByName,
		func(e *client.EggConfiguration) string { return e.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
