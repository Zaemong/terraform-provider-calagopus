package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// The matcher of an egg configuration is the recursive tagged union
// EggConfigurationMatcher (shared/src/models/egg_configuration.rs). The provider
// keeps it as a JSON string and checks it here, so that the panel's form of it
// always equals the configured one after normalizeMatcher.

// matcherMaxDepth is EggConfigurationMatcher::MAX_NESTING_DEPTH: and, or and not
// may nest 3 deep.
const matcherMaxDepth = 3

// matcherMaxUUIDs is the panel's limit on each eggs, nests, nodes and locations list.
const matcherMaxUUIDs = 100

var matcherTypes = []string{"never", "all", "and", "or", "not", "eggs", "nests", "nodes", "locations"}

// normalizeMatcher checks a matcher and returns it as compact JSON with sorted
// keys and lowercase UUIDs, the form the panel stores it in.
func normalizeMatcher(doc string) (string, error) {
	v, err := parseMatcher(json.RawMessage(doc), 0, "matcher")
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	return string(b), err
}

func parseMatcher(raw json.RawMessage, depth int, at string) (map[string]any, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("%s must be a JSON object with a type", at)
	}
	var typ string
	if err := json.Unmarshal(obj["type"], &typ); err != nil || typ == "" {
		return nil, fmt.Errorf("%s needs a type: one of %s", at, strings.Join(matcherTypes, ", "))
	}
	allowed := map[string]bool{"type": true}
	out := map[string]any{"type": typ}
	need := func(key string) (json.RawMessage, error) {
		allowed[key] = true
		v, ok := obj[key]
		if !ok {
			return nil, fmt.Errorf("%s of type %s needs %s", at, typ, key)
		}
		return v, nil
	}
	switch typ {
	case "never", "all":
	case "and", "or", "not":
		if depth >= matcherMaxDepth {
			return nil, fmt.Errorf("%s: and, or and not may nest at most %d deep", at, matcherMaxDepth)
		}
		if typ == "not" {
			v, err := need("matcher")
			if err != nil {
				return nil, err
			}
			inner, err := parseMatcher(v, depth+1, at+".matcher")
			if err != nil {
				return nil, err
			}
			out["matcher"] = inner
			break
		}
		v, err := need("matchers")
		if err != nil {
			return nil, err
		}
		var list []json.RawMessage
		if err := json.Unmarshal(v, &list); err != nil || list == nil {
			return nil, fmt.Errorf("%s.matchers must be a list of matchers", at)
		}
		children := make([]any, 0, len(list))
		for i, c := range list {
			inner, err := parseMatcher(c, depth+1, fmt.Sprintf("%s.matchers[%d]", at, i))
			if err != nil {
				return nil, err
			}
			children = append(children, inner)
		}
		out["matchers"] = children
	case "eggs", "nests", "nodes", "locations":
		v, err := need(typ)
		if err != nil {
			return nil, err
		}
		var ids []string
		if err := json.Unmarshal(v, &ids); err != nil || ids == nil {
			return nil, fmt.Errorf("%s.%s must be a list of UUIDs", at, typ)
		}
		if len(ids) > matcherMaxUUIDs {
			return nil, fmt.Errorf("%s.%s may hold at most %d UUIDs", at, typ, matcherMaxUUIDs)
		}
		for i, id := range ids {
			if !isUUID(id) {
				return nil, fmt.Errorf("%s.%s[%d] = %q is not a UUID", at, typ, i, id)
			}
			ids[i] = strings.ToLower(id)
		}
		out[typ] = ids
	default:
		return nil, fmt.Errorf("%s has unknown type %q: use one of %s", at, typ, strings.Join(matcherTypes, ", "))
	}
	var extra []string
	for k := range obj {
		if !allowed[k] {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return nil, fmt.Errorf("%s of type %s does not take %s", at, typ, strings.Join(extra, ", "))
	}
	return out, nil
}

// matcherValidator checks matcher_json with parseMatcher.
type matcherValidator struct{}

func (matcherValidator) Description(context.Context) string {
	return "must be an egg configuration matcher as JSON"
}

func (v matcherValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (matcherValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := normalizeMatcher(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid matcher", err.Error())
	}
}
