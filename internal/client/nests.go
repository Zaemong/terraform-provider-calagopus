package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Nest is AdminApiNest.
type Nest struct {
	UUID        string    `json:"uuid"`
	Name        string    `json:"name"`
	Author      string    `json:"author"`
	Description *string   `json:"description"`
	Created     time.Time `json:"created"`
}

// CreateNestRequest is the body of POST /api/admin/nests.
type CreateNestRequest struct {
	Name        string  `json:"name"`
	Author      string  `json:"author"`
	Description *string `json:"description,omitempty"`
}

// UpdateNestRequest is the body of PATCH /api/admin/nests/{nest}.
type UpdateNestRequest struct {
	Name        *string          `json:"name,omitempty"`
	Author      *string          `json:"author,omitempty"`
	Description Nullable[string] `json:"description,omitzero"`
}

const nestsPath = "/api/admin/nests"

func nestPath(uuid string) string {
	return nestsPath + "/" + url.PathEscape(uuid)
}

// CreateNest creates a nest and returns it.
func (c *Client) CreateNest(ctx context.Context, req CreateNestRequest) (*Nest, error) {
	var out Nest
	if err := c.createResource(ctx, nestsPath, "nest", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetNest returns the nest with the given UUID.
func (c *Client) GetNest(ctx context.Context, uuid string) (*Nest, error) {
	var out Nest
	if err := c.getResource(ctx, nestPath(uuid), "nest", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateNest changes the fields set in req.
func (c *Client) UpdateNest(ctx context.Context, uuid string, req UpdateNestRequest) error {
	return c.do(ctx, http.MethodPatch, nestPath(uuid), nil, req, nil)
}

type deleteNestRequest struct {
	DeleteEggs bool `json:"delete_eggs"`
}

// DeleteNest deletes a nest. The endpoint requires a JSON body.
//
// With deleteEggs false, the panel refuses with 409 while the nest has eggs.
// With deleteEggs true, it deletes the eggs first, and refuses with 409 if a
// server still uses one of them.
func (c *Client) DeleteNest(ctx context.Context, uuid string, deleteEggs bool) error {
	return c.do(ctx, http.MethodDelete, nestPath(uuid), nil, deleteNestRequest{DeleteEggs: deleteEggs}, nil)
}

// ListNests returns one page of nests.
func (c *Client) ListNests(ctx context.Context, page, perPage int, search string) (*Page[Nest], error) {
	return listResource[Nest](ctx, c, nestsPath, "nests", page, perPage, search)
}

// FindNestByName returns the nest whose name is exactly name.
func (c *Client) FindNestByName(ctx context.Context, name string) (*Nest, error) {
	return findByName(ctx, name, c.ListNests, func(n Nest) string { return n.Name })
}
