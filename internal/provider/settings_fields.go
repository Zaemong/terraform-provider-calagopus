package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

// The settings resources describe their attributes in tables of settingGroup and
// settingField. One table drives the schema, the JSON sent to the panel and the
// values read back, so the hundred or so settings fields are not written out
// three times.
//
// Only configured attributes are managed. An attribute that is not set is not
// sent to the panel, stays null in state and does not show changes made in the
// panel.

type fieldKind int

const (
	kindString fieldKind = iota
	kindInt
	kindBool
	kindFloat
	kindStringList
	kindStringSet
	// kindObject has sub-fields and is sent as one JSON object. All sub-fields
	// are required, because the panel replaces the object as a whole.
	kindObject
	// kindLimitMap is a map of rate limits. Each entry is sent as its own field
	// of the group, such as "client": {"hits": 360, "window_seconds": 30}.
	kindLimitMap
)

type settingField struct {
	name string // attribute name
	json string // JSON name, if it differs from name
	kind fieldKind
	desc string

	// nullable fields can be empty in the panel. An empty string (or 0) in
	// Terraform is sent as null, which clears the field; the panel rejects ""
	// and 0 for these fields, so the two never mean different things.
	nullable bool
	// writeOnly fields are sent from the configuration and never stored.
	writeOnly bool
	// localOnly fields, such as secret_version, are not sent to the panel.
	localOnly bool
	// required is used for the sub-fields of a kindObject.
	required bool

	sub      []settingField // kindObject sub-fields
	limitKey []string       // kindLimitMap keys the panel knows
	// sameItem reports whether a configured set item and the panel's item are the
	// same, for items the panel rewrites (such as 10.0.0.1 into 10.0.0.1/32).
	sameItem func(configured, panel string) bool

	str  []validator.String
	i64  []validator.Int64
	f64  []validator.Float64
	list []validator.List
	set  []validator.Set
}

func (f settingField) jsonName() string {
	if f.json != "" {
		return f.json
	}
	return f.name
}

var limitObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"hits":           types.Int64Type,
	"window_seconds": types.Int64Type,
}}

func (f settingField) attrType() attr.Type {
	switch f.kind {
	case kindString:
		return types.StringType
	case kindInt:
		return types.Int64Type
	case kindBool:
		return types.BoolType
	case kindFloat:
		return types.Float64Type
	case kindStringList:
		return types.ListType{ElemType: types.StringType}
	case kindStringSet:
		return types.SetType{ElemType: types.StringType}
	case kindObject:
		return types.ObjectType{AttrTypes: attrTypes(f.sub)}
	case kindLimitMap:
		return types.MapType{ElemType: limitObjectType}
	}
	panic(fmt.Sprintf("settings field %s: unknown kind %d", f.name, f.kind))
}

func attrTypes(fields []settingField) map[string]attr.Type {
	m := make(map[string]attr.Type, len(fields))
	for _, f := range fields {
		m[f.name] = f.attrType()
	}
	return m
}

func (f settingField) schemaAttribute() schema.Attribute {
	optional, required := !f.required, f.required
	switch f.kind {
	case kindString:
		return schema.StringAttribute{Description: f.desc, Optional: optional, Required: required,
			WriteOnly: f.writeOnly, Sensitive: f.writeOnly, Validators: f.str}
	case kindInt:
		return schema.Int64Attribute{Description: f.desc, Optional: optional, Required: required, Validators: f.i64}
	case kindBool:
		return schema.BoolAttribute{Description: f.desc, Optional: optional, Required: required}
	case kindFloat:
		return schema.Float64Attribute{Description: f.desc, Optional: optional, Required: required, Validators: f.f64}
	case kindStringList:
		return schema.ListAttribute{Description: f.desc, Optional: optional, Required: required,
			ElementType: types.StringType, Validators: f.list}
	case kindStringSet:
		return schema.SetAttribute{Description: f.desc, Optional: optional, Required: required,
			ElementType: types.StringType, Validators: f.set}
	case kindObject:
		return schema.SingleNestedAttribute{Description: f.desc, Optional: optional, Required: required,
			Attributes: schemaAttributes(f.sub)}
	case kindLimitMap:
		return schema.MapNestedAttribute{
			Description: f.desc,
			Optional:    true,
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"hits": schema.Int64Attribute{Description: "Requests allowed in the window. At least 1.",
					Required: true, Validators: atLeast(1)},
				"window_seconds": schema.Int64Attribute{Description: "Length of the window in seconds. At least 1.",
					Required: true, Validators: atLeast(1)},
			}},
			Validators: []validator.Map{mapvalidator.KeysAre(stringvalidator.OneOf(f.limitKey...))},
		}
	}
	panic(fmt.Sprintf("settings field %s: unknown kind %d", f.name, f.kind))
}

func schemaAttributes(fields []settingField) map[string]schema.Attribute {
	m := make(map[string]schema.Attribute, len(fields))
	for _, f := range fields {
		m[f.name] = f.schemaAttribute()
	}
	return m
}

// toJSON returns the value to send for f, and false if it is not sent.
// cfg is used for write-only fields, which are null in the plan.
func (f settingField) toJSON(plan, cfg attr.Value) (any, bool) {
	if f.localOnly {
		return nil, false
	}
	v := plan
	if f.writeOnly {
		v = cfg
	}
	if v == nil || v.IsNull() || v.IsUnknown() {
		return nil, false
	}
	switch f.kind {
	case kindString:
		s := v.(types.String).ValueString()
		if f.nullable && s == "" {
			return nil, true
		}
		return s, true
	case kindInt:
		n := v.(types.Int64).ValueInt64()
		if f.nullable && n == 0 {
			return nil, true
		}
		return n, true
	case kindBool:
		return v.(types.Bool).ValueBool(), true
	case kindFloat:
		return v.(types.Float64).ValueFloat64(), true
	case kindStringList:
		return stringElements(v.(types.List).Elements()), true
	case kindStringSet:
		return stringElements(v.(types.Set).Elements()), true
	case kindObject:
		planAttrs := v.(types.Object).Attributes()
		var cfgAttrs map[string]attr.Value
		if o, ok := cfg.(types.Object); ok && !o.IsNull() && !o.IsUnknown() {
			cfgAttrs = o.Attributes()
		}
		return fieldsToJSON(f.sub, planAttrs, cfgAttrs), true
	case kindLimitMap:
		out := map[string]any{}
		for k, e := range v.(types.Map).Elements() {
			a := e.(types.Object).Attributes()
			out[k] = map[string]any{
				"hits":           a["hits"].(types.Int64).ValueInt64(),
				"window_seconds": a["window_seconds"].(types.Int64).ValueInt64(),
			}
		}
		return out, true
	}
	return nil, false
}

func fieldsToJSON(fields []settingField, plan, cfg map[string]attr.Value) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		v, ok := f.toJSON(plan[f.name], cfg[f.name])
		if !ok {
			continue
		}
		if f.kind == kindLimitMap {
			for k, e := range v.(map[string]any) {
				out[k] = e
			}
			continue
		}
		out[f.jsonName()] = v
	}
	return out
}

func stringElements(elems []attr.Value) []string {
	out := make([]string, 0, len(elems))
	for _, e := range elems {
		out = append(out, e.(types.String).ValueString())
	}
	return out
}

// fromJSON returns the state value of f. group is the panel's JSON object that
// holds the field, and prior is the value in the plan or state before the call:
// a null prior means the attribute is not managed and stays null.
func (f settingField) fromJSON(group map[string]any, prior attr.Value) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	null := nullValue(f.attrType())
	if prior == nil || prior.IsNull() || prior.IsUnknown() {
		return null, diags
	}
	if f.writeOnly {
		return null, diags
	}
	if f.localOnly {
		return prior, diags
	}
	if f.kind == kindLimitMap {
		return f.limitsFromJSON(group, prior.(types.Map))
	}

	raw, present := group[f.jsonName()]
	if !present {
		// The panel no longer has the field, such as site_key after the captcha
		// type changed to none. Null shows the drift.
		return null, diags
	}
	if raw == nil {
		switch {
		case f.nullable && f.kind == kindString:
			return types.StringValue(""), diags
		case f.nullable && f.kind == kindInt:
			return types.Int64Value(0), diags
		}
		return null, diags
	}

	switch f.kind {
	case kindString:
		s, ok := raw.(string)
		if !ok {
			return null, unexpectedType(f, raw)
		}
		return types.StringValue(s), diags
	case kindInt:
		n, ok := raw.(json.Number)
		if !ok {
			return null, unexpectedType(f, raw)
		}
		i, err := n.Int64()
		if err != nil {
			return null, unexpectedType(f, raw)
		}
		return types.Int64Value(i), diags
	case kindBool:
		b, ok := raw.(bool)
		if !ok {
			return null, unexpectedType(f, raw)
		}
		return types.BoolValue(b), diags
	case kindFloat:
		n, ok := raw.(json.Number)
		if !ok {
			return null, unexpectedType(f, raw)
		}
		x, err := n.Float64()
		if err != nil {
			return null, unexpectedType(f, raw)
		}
		return types.Float64Value(x), diags
	case kindStringList, kindStringSet:
		items, ok := toStrings(raw)
		if !ok {
			return null, unexpectedType(f, raw)
		}
		if f.kind == kindStringList {
			v, d := types.ListValueFrom(context.Background(), types.StringType, items)
			diags.Append(d...)
			return v, diags
		}
		if f.sameItem != nil {
			items = keepSpelling(items, stringElements(prior.(types.Set).Elements()), f.sameItem)
		}
		v, d := types.SetValueFrom(context.Background(), types.StringType, items)
		diags.Append(d...)
		return v, diags
	case kindObject:
		obj, ok := raw.(map[string]any)
		if !ok {
			return null, unexpectedType(f, raw)
		}
		return objectFromJSON(f.sub, obj, prior.(types.Object))
	}
	return null, diags
}

func (f settingField) limitsFromJSON(group map[string]any, prior types.Map) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := map[string]attr.Value{}
	for k := range prior.Elements() {
		obj, ok := group[k].(map[string]any)
		if !ok {
			continue
		}
		hits, _ := obj["hits"].(json.Number).Int64()
		window, _ := obj["window_seconds"].(json.Number).Int64()
		v, d := types.ObjectValue(limitObjectType.AttrTypes, map[string]attr.Value{
			"hits":           types.Int64Value(hits),
			"window_seconds": types.Int64Value(window),
		})
		diags.Append(d...)
		out[k] = v
	}
	v, d := types.MapValue(limitObjectType, out)
	diags.Append(d...)
	return v, diags
}

func objectFromJSON(fields []settingField, obj map[string]any, prior types.Object) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	priorAttrs := prior.Attributes()
	attrs := make(map[string]attr.Value, len(fields))
	for _, f := range fields {
		v, d := f.fromJSON(obj, priorAttrs[f.name])
		diags.Append(d...)
		attrs[f.name] = v
	}
	v, d := types.ObjectValue(attrTypes(fields), attrs)
	diags.Append(d...)
	return v, diags
}

func toStrings(raw any) ([]string, bool) {
	arr, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// keepSpelling replaces each panel item with the configured item it matches.
func keepSpelling(panel, configured []string, same func(string, string) bool) []string {
	out := make([]string, 0, len(panel))
	for _, p := range panel {
		item := p
		for _, c := range configured {
			if same(c, p) {
				item = c
				break
			}
		}
		out = append(out, item)
	}
	return out
}

func unexpectedType(f settingField, raw any) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.AddError("Unexpected settings value",
		fmt.Sprintf("The panel returned %T for %s. This is a bug in the provider, or the panel version is not supported.", raw, f.name))
	return diags
}

func nullValue(t attr.Type) attr.Value {
	switch t := t.(type) {
	case basetypes.StringType:
		return types.StringNull()
	case basetypes.Int64Type:
		return types.Int64Null()
	case basetypes.BoolType:
		return types.BoolNull()
	case basetypes.Float64Type:
		return types.Float64Null()
	case types.ListType:
		return types.ListNull(t.ElemType)
	case types.SetType:
		return types.SetNull(t.ElemType)
	case types.MapType:
		return types.MapNull(t.ElemType)
	case types.ObjectType:
		return types.ObjectNull(t.AttrTypes)
	}
	panic(fmt.Sprintf("nullValue: unsupported type %T", t))
}

// settingGroup is one nested attribute of a settings resource, such as app.
type settingGroup struct {
	name   string // attribute name
	json   string // JSON key, if it differs from name
	desc   string
	fields []settingField

	// variants is set for the groups the panel stores as one tagged value
	// (storage_driver, mail_mode, captcha_provider). The whole object is sent
	// on every update, and the "type" field picks the variant.
	variants map[string]variant
	// adjust changes the JSON before it is sent, for names that differ by type.
	adjust func(map[string]any)
}

// variant lists the fields one type of a tagged group needs and accepts, besides
// type and secret_version.
type variant struct {
	required []string
	optional []string
}

func (g settingGroup) jsonName() string {
	if g.json != "" {
		return g.json
	}
	return g.name
}

func (g settingGroup) objectType() types.ObjectType {
	return types.ObjectType{AttrTypes: attrTypes(g.fields)}
}

func (g settingGroup) schemaAttribute() schema.Attribute {
	return schema.SingleNestedAttribute{
		Description: g.desc,
		Optional:    true,
		Attributes:  schemaAttributes(g.fields),
	}
}

func (g settingGroup) read(ctx context.Context, src interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}) (types.Object, diag.Diagnostics) {
	var obj types.Object
	diags := src.GetAttribute(ctx, path.Root(g.name), &obj)
	return obj, diags
}

// toJSON adds the group's configured fields to body.
func (g settingGroup) toJSON(plan, cfg types.Object, body client.Settings) {
	if plan.IsNull() || plan.IsUnknown() {
		return
	}
	var cfgAttrs map[string]attr.Value
	if !cfg.IsNull() && !cfg.IsUnknown() {
		cfgAttrs = cfg.Attributes()
	}
	m := fieldsToJSON(g.fields, plan.Attributes(), cfgAttrs)
	if g.adjust != nil {
		g.adjust(m)
	}
	body[g.jsonName()] = m
}

// fromJSON returns the group's state from the panel's settings. A null prior
// stays null.
func (g settingGroup) fromJSON(s client.Settings, prior types.Object) (types.Object, diag.Diagnostics) {
	if prior.IsNull() || prior.IsUnknown() {
		return types.ObjectNull(g.objectType().AttrTypes), nil
	}
	return objectFromJSON(g.fields, s.Group(g.jsonName()), prior)
}

// validateVariant checks that a tagged group sets the fields its type needs and
// no fields of other types.
func (g settingGroup) validateVariant(obj types.Object, diags *diag.Diagnostics) {
	if g.variants == nil || obj.IsNull() || obj.IsUnknown() {
		return
	}
	attrs := obj.Attributes()
	typ, ok := attrs["type"].(types.String)
	if !ok || typ.IsNull() || typ.IsUnknown() {
		return
	}
	v, ok := g.variants[typ.ValueString()]
	if !ok {
		return // the OneOf validator on type reports it
	}
	allowed := map[string]bool{"type": true, "secret_version": true}
	for _, n := range v.required {
		allowed[n] = true
		if a := attrs[n]; a == nil || a.IsNull() {
			diags.AddAttributeError(path.Root(g.name).AtName(n), "Missing attribute",
				fmt.Sprintf("%s.%s is required when %s.type is %q.", g.name, n, g.name, typ.ValueString()))
		}
	}
	for _, n := range v.optional {
		allowed[n] = true
	}
	names := make([]string, 0, len(attrs))
	for n := range attrs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !allowed[n] && !attrs[n].IsNull() {
			diags.AddAttributeError(path.Root(g.name).AtName(n), "Attribute not used by this type",
				fmt.Sprintf("%s.%s is not used when %s.type is %q. Remove it.", g.name, n, g.name, typ.ValueString()))
		}
	}
}

// variantNames returns the types of a tagged group in a stable order, for
// descriptions and validators.
func (g settingGroup) variantNames() []string {
	names := make([]string, 0, len(g.variants))
	for n := range g.variants {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// settingsTable is the list of groups of one resource.
type settingsTable []settingGroup

func (t settingsTable) schemaAttributes() map[string]schema.Attribute {
	m := make(map[string]schema.Attribute, len(t))
	for _, g := range t {
		m[g.name] = g.schemaAttribute()
	}
	return m
}

// body builds the PUT body from the plan and the configuration.
func (t settingsTable) body(ctx context.Context, plan tfsdk.Plan, config tfsdk.Config) (client.Settings, diag.Diagnostics) {
	var diags diag.Diagnostics
	body := client.Settings{}
	for _, g := range t {
		p, d := g.read(ctx, plan)
		diags.Append(d...)
		c, d := g.read(ctx, config)
		diags.Append(d...)
		if diags.HasError() {
			return nil, diags
		}
		g.toJSON(p, c, body)
	}
	return body, diags
}

// setState writes every group read from the panel into state.
func (t settingsTable) setState(ctx context.Context, s client.Settings, prior interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, g := range t {
		p, d := g.read(ctx, prior)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		v, d := g.fromJSON(s, p)
		diags.Append(d...)
		diags.Append(state.SetAttribute(ctx, path.Root(g.name), v)...)
	}
	return diags
}

// sameCIDR compares IP networks the way the panel stores them: an address
// without a prefix length is a /32 (or /128) network.
func sameCIDR(configured, panel string) bool {
	return withPrefix(configured) == withPrefix(panel)
}

func withPrefix(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.Contains(s, "/") {
		return s
	}
	if strings.Contains(s, ":") {
		return s + "/128"
	}
	return s + "/32"
}
