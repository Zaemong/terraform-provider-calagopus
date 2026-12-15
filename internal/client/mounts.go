package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Mount is AdminApiMount: a host directory that Wings bind-mounts into server
// containers.
type Mount struct {
	UUID          string    `json:"uuid"`
	Name          string    `json:"name"`
	Description   *string   `json:"description"`
	Source        string    `json:"source"`
	Target        string    `json:"target"`
	ReadOnly      bool      `json:"read_only"`
	UserMountable bool      `json:"user_mountable"`
	Created       time.Time `json:"created"`
}

// CreateMountRequest is CreateMountOptions, the body of POST /api/admin/mounts.
type CreateMountRequest struct {
	Name          string  `json:"name"`
	Description   *string `json:"description,omitempty"`
	Source        string  `json:"source"`
	Target        string  `json:"target"`
	ReadOnly      bool    `json:"read_only"`
	UserMountable bool    `json:"user_mountable"`
}

// UpdateMountRequest is UpdateMountOptions, the body of PATCH
// /api/admin/mounts/{mount}. Unset fields are left unchanged by the panel.
type UpdateMountRequest struct {
	Name          Nullable[string] `json:"name,omitzero"`
	Description   Nullable[string] `json:"description,omitzero"`
	Source        Nullable[string] `json:"source,omitzero"`
	Target        Nullable[string] `json:"target,omitzero"`
	ReadOnly      Nullable[bool]   `json:"read_only,omitzero"`
	UserMountable Nullable[bool]   `json:"user_mountable,omitzero"`
}

const mountsPath = "/api/admin/mounts"

func mountPath(uuid string) string {
	return mountsPath + "/" + url.PathEscape(uuid)
}

// CreateMount creates a mount. The panel answers 409 when the name, or the pair
// of source and target, is taken.
func (c *Client) CreateMount(ctx context.Context, req CreateMountRequest) (*Mount, error) {
	var out Mount
	if err := c.createResource(ctx, mountsPath, "mount", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetMount(ctx context.Context, uuid string) (*Mount, error) {
	var out Mount
	if err := c.getResource(ctx, mountPath(uuid), "mount", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateMount changes the fields set in req. The panel returns an empty body.
func (c *Client) UpdateMount(ctx context.Context, uuid string, req UpdateMountRequest) error {
	return c.do(ctx, http.MethodPatch, mountPath(uuid), nil, req, nil)
}

// DeleteMount deletes a mount. The panel never refuses: the database removes
// the mount's links to eggs, nodes and servers with it (ON DELETE CASCADE).
func (c *Client) DeleteMount(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, mountPath(uuid), nil, nil, nil)
}

func (c *Client) ListMounts(ctx context.Context, page, perPage int, search string) (*Page[Mount], error) {
	return listResource[Mount](ctx, c, mountsPath, "mounts", page, perPage, search)
}

func (c *Client) FindMountByName(ctx context.Context, name string) (*Mount, error) {
	return findByName(ctx, name, c.ListMounts, func(m Mount) string { return m.Name })
}

// MountParent is a node or a server, whose mounts are listed under
// /api/admin/<parent>/<uuid>/mounts.
type MountParent string

const (
	NodeMounts   MountParent = "nodes"
	ServerMounts MountParent = "servers"
)

func parentMountsPath(parent MountParent, uuid string) string {
	return "/api/admin/" + string(parent) + "/" + url.PathEscape(uuid) + "/mounts"
}

func eggMountsPath(nest, egg string) string {
	return eggPath(nest, egg) + "/mounts"
}

// LinkMount adds a mount to a node or a server. For a server the panel answers
// 404 unless the mount is linked to both the server's node and its egg.
func (c *Client) LinkMount(ctx context.Context, parent MountParent, uuid, mount string) error {
	return c.do(ctx, http.MethodPost, parentMountsPath(parent, uuid), nil, map[string]string{"mount_uuid": mount}, nil)
}

func (c *Client) UnlinkMount(ctx context.Context, parent MountParent, uuid, mount string) error {
	return c.do(ctx, http.MethodDelete, parentMountsPath(parent, uuid)+"/"+url.PathEscape(mount), nil, nil, nil)
}

// MountLinked reports whether the mount is linked to the node or server. It
// returns a not-found error when the node or server does not exist.
func (c *Client) MountLinked(ctx context.Context, parent MountParent, uuid, mount string) (bool, error) {
	type link struct {
		Mount struct {
			UUID string `json:"uuid"`
		} `json:"mount"`
	}
	// The search matches mount UUIDs by prefix, so it narrows the list to this mount.
	p, err := listResource[link](ctx, c, parentMountsPath(parent, uuid), "mounts", 1, MaxPerPage, mount)
	if err != nil {
		return false, err
	}
	for _, l := range p.Data {
		if l.Mount.UUID == mount {
			return true, nil
		}
	}
	return false, nil
}

// LinkEggMount lets servers of an egg use a mount.
func (c *Client) LinkEggMount(ctx context.Context, nest, egg, mount string) error {
	return c.do(ctx, http.MethodPost, eggMountsPath(nest, egg), nil, map[string]string{"mount_uuid": mount}, nil)
}

func (c *Client) UnlinkEggMount(ctx context.Context, nest, egg, mount string) error {
	return c.do(ctx, http.MethodDelete, eggMountsPath(nest, egg)+"/"+url.PathEscape(mount), nil, nil, nil)
}

// MountEggNest returns the UUID of the nest of the egg if the mount is linked to
// the egg, and "" if it is not. It looks from the mount's side, so it needs no
// nest UUID and still finds the link after the egg moves to another nest. It
// returns a not-found error when the mount does not exist.
func (c *Client) MountEggNest(ctx context.Context, mount, egg string) (string, error) {
	type link struct {
		Nest struct {
			UUID string `json:"uuid"`
		} `json:"nest"`
		NestEgg struct {
			UUID string `json:"uuid"`
		} `json:"nest_egg"`
	}
	// The search matches egg UUIDs by prefix.
	p, err := listResource[link](ctx, c, mountPath(mount)+"/nest-eggs", "nest_egg_mounts", 1, MaxPerPage, egg)
	if err != nil {
		return "", err
	}
	for _, l := range p.Data {
		if l.NestEgg.UUID == egg {
			return l.Nest.UUID, nil
		}
	}
	return "", nil
}
