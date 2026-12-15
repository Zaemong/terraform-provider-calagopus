package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// EggConfiguration is AdminApiEggConfiguration
// (shared/src/models/egg_configuration.rs). The matcher is a recursive tagged
// union, so it is kept as raw JSON. A nil config section means "not set": the
// section of an earlier matching configuration applies.
type EggConfiguration struct {
	UUID              string                `json:"uuid"`
	Name              string                `json:"name"`
	Description       *string               `json:"description"`
	Order             int64                 `json:"order"`
	Matcher           json.RawMessage       `json:"matcher"`
	ConfigAllocations *EggConfigAllocations `json:"config_allocations"`
	ConfigStartup     *EggConfigStartup     `json:"config_startup"`
	ConfigRoutes      *EggConfigRoutes      `json:"config_routes"`
	ConfigFeatures    *EggConfigFeatures    `json:"config_features"`
	Created           time.Time             `json:"created"`
}

type EggConfigAllocations struct {
	UserSelfAssign EggConfigUserSelfAssign `json:"user_self_assign"`
	Deployment     EggConfigDeployment     `json:"deployment"`
}

type EggConfigUserSelfAssign struct {
	Enabled                  bool  `json:"enabled"`
	RequirePrimaryAllocation bool  `json:"require_primary_allocation"`
	StartPort                int64 `json:"start_port"`
	EndPort                  int64 `json:"end_port"`
}

type EggConfigDeployment struct {
	Dedicated  bool                            `json:"dedicated"`
	Primary    *EggConfigPrimaryAllocation     `json:"primary"`
	Additional []EggConfigAdditionalAllocation `json:"additional"`
}

type EggConfigPrimaryAllocation struct {
	StartPort        int64   `json:"start_port"`
	EndPort          int64   `json:"end_port"`
	AssignToVariable *string `json:"assign_to_variable"`
}

type EggConfigAdditionalAllocation struct {
	Mode             EggConfigAllocationMode `json:"mode"`
	AssignToVariable *string                 `json:"assign_to_variable"`
}

// EggConfigAllocationMode is EggConfigAllocationDeploymentAdditionalAllocationMode:
// random, range (start_port, end_port), or add_primary, subtract_primary,
// multiply_primary, divide_primary (value).
type EggConfigAllocationMode struct {
	Type      string   `json:"type"`
	StartPort *int64   `json:"start_port,omitempty"`
	EndPort   *int64   `json:"end_port,omitempty"`
	Value     *float64 `json:"value,omitempty"`
}

type EggConfigStartup struct {
	AllowCustomStartupCommand bool `json:"allow_custom_startup_command"`
}

type EggConfigRoutes struct {
	Order []EggConfigRouteItem `json:"order"`
}

// EggConfigRouteItem is RouteOrderItem (shared/src/settings/mod.rs): route
// (path, icon), divider (name, name_translations) or redirect (name,
// name_translations, destination, icon).
type EggConfigRouteItem struct {
	Type             string            `json:"type"`
	Path             *string           `json:"path,omitempty"`
	Icon             *string           `json:"icon,omitempty"`
	Name             *string           `json:"name,omitempty"`
	NameTranslations map[string]string `json:"name_translations,omitempty"`
	Destination      *string           `json:"destination,omitempty"`
}

// MarshalJSON sends the fields of the item's type only. divider and redirect
// need name_translations even when it is empty.
func (i EggConfigRouteItem) MarshalJSON() ([]byte, error) {
	m := map[string]any{"type": i.Type}
	switch i.Type {
	case "route":
		m["path"] = i.Path
		if i.Icon != nil {
			m["icon"] = i.Icon
		}
	case "divider", "redirect":
		m["name"] = i.Name
		tr := i.NameTranslations
		if tr == nil {
			tr = map[string]string{}
		}
		m["name_translations"] = tr
		if i.Type == "redirect" {
			m["destination"] = i.Destination
			if i.Icon != nil {
				m["icon"] = i.Icon
			}
		}
	}
	return json.Marshal(m)
}

// EggConfigFeatures holds per-feature switches. A nil field leaves the value of
// an earlier matching configuration in place.
type EggConfigFeatures struct {
	Firewall       *bool `json:"firewall"`
	PrivateNetwork *bool `json:"private_network"`
}

// EggConfigurationRequest is the body of POST and PATCH
// /api/admin/egg-configurations. The provider sends every field; on PATCH a null
// description or config section clears it.
type EggConfigurationRequest struct {
	Name              string                `json:"name"`
	Description       *string               `json:"description"`
	Order             int64                 `json:"order"`
	Matcher           json.RawMessage       `json:"matcher"`
	ConfigAllocations *EggConfigAllocations `json:"config_allocations"`
	ConfigStartup     *EggConfigStartup     `json:"config_startup"`
	ConfigRoutes      *EggConfigRoutes      `json:"config_routes"`
	ConfigFeatures    *EggConfigFeatures    `json:"config_features"`
}

const eggConfigurationsPath = "/api/admin/egg-configurations"

func eggConfigurationPath(uuid string) string {
	return eggConfigurationsPath + "/" + url.PathEscape(uuid)
}

func (c *Client) CreateEggConfiguration(ctx context.Context, req EggConfigurationRequest) (*EggConfiguration, error) {
	var out EggConfiguration
	if err := c.createResource(ctx, eggConfigurationsPath, "egg_configuration", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetEggConfiguration(ctx context.Context, uuid string) (*EggConfiguration, error) {
	var out EggConfiguration
	if err := c.getResource(ctx, eggConfigurationPath(uuid), "egg_configuration", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateEggConfiguration(ctx context.Context, uuid string, req EggConfigurationRequest) error {
	return c.do(ctx, http.MethodPatch, eggConfigurationPath(uuid), nil, req, nil)
}

func (c *Client) DeleteEggConfiguration(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, eggConfigurationPath(uuid), nil, nil, nil)
}

func (c *Client) ListEggConfigurations(ctx context.Context, page, perPage int, search string) (*Page[EggConfiguration], error) {
	return listResource[EggConfiguration](ctx, c, eggConfigurationsPath, "egg_configurations", page, perPage, search)
}

func (c *Client) FindEggConfigurationByName(ctx context.Context, name string) (*EggConfiguration, error) {
	return findByName(ctx, name, c.ListEggConfigurations, func(e EggConfiguration) string { return e.Name })
}
