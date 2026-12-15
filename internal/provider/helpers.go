package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var uuidRegexp = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// sshKeyRegexp matches an OpenSSH public key line: "<algorithm> <base64> [comment]".
var sshKeyRegexp = regexp.MustCompile(`^\s*[A-Za-z0-9@.-]+\s+[A-Za-z0-9+/]+=*(\s.*)?$`)

func isUUID(s string) bool {
	return uuidRegexp.MatchString(s)
}

func uuidValidator() validator.String {
	return stringvalidator.RegexMatches(uuidRegexp, "must be a UUID")
}

// stringPtr returns nil for a null or unknown value.
func stringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// resolveImportID returns id unchanged if it is a UUID. Otherwise it treats id as an
// exact name and looks it up with find. kind is used in error messages ("location").
func resolveImportID[T any](
	ctx context.Context,
	id, kind string,
	find func(context.Context, string) (*T, error),
	uuidOf func(*T) string,
) (string, diag.Diagnostics) {
	var diags diag.Diagnostics
	if isUUID(id) {
		return id, diags
	}
	v, err := find(ctx, id)
	if errors.Is(err, client.ErrNotFound) {
		diags.AddError(fmt.Sprintf("%s not found", capitalize(kind)),
			fmt.Sprintf("No %s is named %q. Pass a %s UUID or an exact name.", kind, id, kind))
		return "", diags
	}
	if err != nil {
		diags.AddError(fmt.Sprintf("Failed to look up %s", kind), err.Error())
		return "", diags
	}
	return uuidOf(v), diags
}

// existsError is the error for a 409 on create: the name is taken by a resource
// that Terraform does not manage yet.
func existsError(kind, name string, err error) (string, string) {
	return fmt.Sprintf("%s already exists", capitalize(kind)),
		fmt.Sprintf("The panel already has a %s named %q. To manage it with Terraform, import it:\n\n"+
			"  terraform import <address> %q\n\n%s", kind, name, name, err)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func formatTime(t time.Time) types.String {
	return types.StringValue(t.Format(time.RFC3339))
}
