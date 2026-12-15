package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// User is the part of AdminApiUser the provider reads.
type User struct {
	UUID          string    `json:"uuid"`
	ExternalID    *string   `json:"external_id"`
	Username      string    `json:"username"`
	Role          *UserRole `json:"role"`
	Email         string    `json:"email"`
	NameFirst     *string   `json:"name_first"`
	NameLast      *string   `json:"name_last"`
	Admin         bool      `json:"admin"`
	Frozen        bool      `json:"frozen"`
	Suspended     bool      `json:"suspended"`
	TOTPEnabled   bool      `json:"totp_enabled"`
	EmailVerified bool      `json:"email_verified"`
	Language      string    `json:"language"`
	HasPassword   bool      `json:"has_password"`
	Created       time.Time `json:"created"`
}

// UserRole holds the fields of the user's role the provider reads.
type UserRole struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// RoleUUID returns the UUID of the user's role, or nil.
func (u *User) RoleUUID() *string {
	if u.Role == nil {
		return nil
	}
	return &u.Role.UUID
}

// CreateUserRequest is the body of POST /api/admin/users. Only an administrator
// signed in with a session may set admin or role_uuid.
type CreateUserRequest struct {
	RoleUUID    *string `json:"role_uuid,omitempty"`
	ExternalID  *string `json:"external_id,omitempty"`
	Username    string  `json:"username"`
	Email       string  `json:"email"`
	NameFirst   *string `json:"name_first,omitempty"`
	NameLast    *string `json:"name_last,omitempty"`
	Password    *string `json:"password,omitempty"`
	Admin       bool    `json:"admin"`
	Frozen      bool    `json:"frozen"`
	Suspended   bool    `json:"suspended"`
	VerifyEmail bool    `json:"verify_email"`
	Language    string  `json:"language"`
}

// UpdateUserRequest is the body of PATCH /api/admin/users/{user}. Only an
// administrator signed in with a session may change admin, role_uuid, or another
// user's email or password, or change an administrator at all.
type UpdateUserRequest struct {
	RoleUUID   Nullable[string] `json:"role_uuid,omitzero"`
	ExternalID Nullable[string] `json:"external_id,omitzero"`
	Username   Nullable[string] `json:"username,omitzero"`
	Email      Nullable[string] `json:"email,omitzero"`
	NameFirst  Nullable[string] `json:"name_first,omitzero"`
	NameLast   Nullable[string] `json:"name_last,omitzero"`
	Password   Nullable[string] `json:"password,omitzero"`
	Admin      Nullable[bool]   `json:"admin,omitzero"`
	Frozen     Nullable[bool]   `json:"frozen,omitzero"`
	Suspended  Nullable[bool]   `json:"suspended,omitzero"`
	Language   Nullable[string] `json:"language,omitzero"`
}

const usersPath = "/api/admin/users"

func userPath(uuid string) string {
	return usersPath + "/" + url.PathEscape(uuid)
}

// CreateUser creates a user and returns it.
func (c *Client) CreateUser(ctx context.Context, req CreateUserRequest) (*User, error) {
	var out User
	if err := c.createResource(ctx, usersPath, "user", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetUser returns the user with the given UUID.
func (c *Client) GetUser(ctx context.Context, uuid string) (*User, error) {
	var out User
	if err := c.getResource(ctx, userPath(uuid), "user", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateUser changes the fields set in req. The panel returns an empty body.
func (c *Client) UpdateUser(ctx context.Context, uuid string, req UpdateUserRequest) error {
	return c.do(ctx, http.MethodPatch, userPath(uuid), nil, req, nil)
}

// DeleteUser deletes a user. The panel refuses with 400 while the user owns servers.
func (c *Client) DeleteUser(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, userPath(uuid), nil, nil, nil)
}

// ListUsers returns one page of users. search matches the username and email.
func (c *Client) ListUsers(ctx context.Context, page, perPage int, search string) (*Page[User], error) {
	return listResource[User](ctx, c, usersPath, "users", page, perPage, search)
}

// FindUserByUsername returns the user whose username is exactly username.
func (c *Client) FindUserByUsername(ctx context.Context, username string) (*User, error) {
	return findByName(ctx, username, c.ListUsers, func(u User) string { return u.Username })
}
