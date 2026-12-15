package provider

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// urlType is a string attribute holding an http(s) URL that the panel rewrites
// when it reads it back. The panel parses node URLs with the WHATWG URL parser
// and returns the serialized form, so "https://Wings.example.com:443" comes back
// as "https://wings.example.com/". Two spellings of the same URL are equal for
// Terraform, so the configured spelling stays in state and plans stay empty.
type urlType struct {
	basetypes.StringType
}

var (
	_ basetypes.StringTypable                    = urlType{}
	_ basetypes.StringValuableWithSemanticEquals = urlValue{}
)

func (t urlType) Equal(o attr.Type) bool {
	_, ok := o.(urlType)
	return ok
}

func (t urlType) String() string { return "urlType" }

func (t urlType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return urlValue{StringValue: in}, nil
}

func (t urlType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	v, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	s, ok := v.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", v)
	}
	return urlValue{StringValue: s}, nil
}

func (t urlType) ValueType(context.Context) attr.Value { return urlValue{} }

// urlValue is a value of urlType.
type urlValue struct {
	basetypes.StringValue
}

func urlString(s string) urlValue                 { return urlValue{StringValue: basetypes.NewStringValue(s)} }
func urlPointer(s *string) urlValue               { return urlValue{StringValue: basetypes.NewStringPointerValue(s)} }
func (v urlValue) Type(context.Context) attr.Type { return urlType{} }

func (v urlValue) Equal(o attr.Value) bool {
	ov, ok := o.(urlValue)
	return ok && v.StringValue.Equal(ov.StringValue)
}

func (v urlValue) StringSemanticEquals(_ context.Context, newValuable basetypes.StringValuable) (bool, diag.Diagnostics) {
	nv, ok := newValuable.(urlValue)
	if !ok {
		return false, nil
	}
	return sameURL(v.ValueString(), nv.ValueString()), nil
}

// sameURL reports whether two http(s) URLs serialize the same way.
func sameURL(a, b string) bool {
	if a == b {
		return true
	}
	na, okA := normalizeURL(a)
	nb, okB := normalizeURL(b)
	return okA && okB && na == nb
}

// normalizeURL does the parts of WHATWG URL serialization that matter for the
// URLs people write for nodes: lower-case scheme and host, no default port, and
// "/" for an empty path.
func normalizeURL(s string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host == "" {
		return "", false
	}
	u.Scheme = strings.ToLower(u.Scheme)
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	u.Host = host
	if u.Path == "" && u.RawPath == "" {
		u.Path = "/"
	}
	return u.String(), true
}
