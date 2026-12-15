package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Role is AdminApiRole.
type Role struct {
	UUID              string    `json:"uuid"`
	Name              string    `json:"name"`
	Description       *string   `json:"description"`
	RequireTwoFactor  bool      `json:"require_two_factor"`
	AdminPermissions  []string  `json:"admin_permissions"`
	ServerPermissions []string  `json:"server_permissions"`
	Created           time.Time `json:"created"`
}

// CreateRoleRequest is the body of POST /api/admin/roles.
// The panel requires both permission lists, so they are sent even when empty.
type CreateRoleRequest struct {
	Name              string   `json:"name"`
	Description       *string  `json:"description,omitempty"`
	RequireTwoFactor  bool     `json:"require_two_factor"`
	AdminPermissions  []string `json:"admin_permissions"`
	ServerPermissions []string `json:"server_permissions"`
}

// UpdateRoleRequest is the body of PATCH /api/admin/roles/{role}.
// Only description can be cleared with null. For the permission lists, nil is sent
// as null, which the panel ignores, and an empty non-nil slice removes every permission.
type UpdateRoleRequest struct {
	Name              *string          `json:"name,omitempty"`
	Description       Nullable[string] `json:"description,omitzero"`
	RequireTwoFactor  *bool            `json:"require_two_factor,omitempty"`
	AdminPermissions  []string         `json:"admin_permissions"`
	ServerPermissions []string         `json:"server_permissions"`
}

const rolesPath = "/api/admin/roles"

func rolePath(uuid string) string {
	return rolesPath + "/" + url.PathEscape(uuid)
}

// CreateRole creates a role and returns it.
func (c *Client) CreateRole(ctx context.Context, req CreateRoleRequest) (*Role, error) {
	var out Role
	if err := c.createResource(ctx, rolesPath, "role", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetRole returns the role with the given UUID.
func (c *Client) GetRole(ctx context.Context, uuid string) (*Role, error) {
	var out Role
	if err := c.getResource(ctx, rolePath(uuid), "role", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateRole changes the fields set in req.
func (c *Client) UpdateRole(ctx context.Context, uuid string, req UpdateRoleRequest) error {
	return c.do(ctx, http.MethodPatch, rolePath(uuid), nil, req, nil)
}

// DeleteRole deletes a role.
func (c *Client) DeleteRole(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, rolePath(uuid), nil, nil, nil)
}

// ListRoles returns one page of roles.
func (c *Client) ListRoles(ctx context.Context, page, perPage int, search string) (*Page[Role], error) {
	return listResource[Role](ctx, c, rolesPath, "roles", page, perPage, search)
}

// FindRoleByName returns the role whose name is exactly name.
func (c *Client) FindRoleByName(ctx context.Context, name string) (*Role, error) {
	return findByName(ctx, name, c.ListRoles, func(r Role) string { return r.Name })
}
