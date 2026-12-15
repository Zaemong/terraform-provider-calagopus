package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// Location is AdminApiLocation.
type Location struct {
	UUID                string               `json:"uuid"`
	Name                string               `json:"name"`
	Description         *string              `json:"description"`
	Flag                *string              `json:"flag"`
	BackupConfiguration *BackupConfiguration `json:"backup_configuration"`
	Created             time.Time            `json:"created"`
}

// BackupConfiguration holds the fields of AdminApiBackupConfiguration the provider reads.
type BackupConfiguration struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// BackupConfigurationUUID returns the UUID of the location's backup configuration, or nil.
func (l *Location) BackupConfigurationUUID() *string {
	if l.BackupConfiguration == nil {
		return nil
	}
	return &l.BackupConfiguration.UUID
}

// CreateLocationRequest is the body of POST /api/admin/locations.
type CreateLocationRequest struct {
	Name                    string  `json:"name"`
	Description             *string `json:"description,omitempty"`
	Flag                    *string `json:"flag,omitempty"`
	BackupConfigurationUUID *string `json:"backup_configuration_uuid,omitempty"`
}

// UpdateLocationRequest is the body of PATCH /api/admin/locations/{location}.
// Unset fields are left unchanged by the panel.
type UpdateLocationRequest struct {
	Name                    Nullable[string] `json:"name,omitzero"`
	Description             Nullable[string] `json:"description,omitzero"`
	Flag                    Nullable[string] `json:"flag,omitzero"`
	BackupConfigurationUUID Nullable[string] `json:"backup_configuration_uuid,omitzero"`
}

const locationsPath = "/api/admin/locations"

func locationPath(uuid string) string {
	return locationsPath + "/" + url.PathEscape(uuid)
}

// CreateLocation creates a location and returns it.
func (c *Client) CreateLocation(ctx context.Context, req CreateLocationRequest) (*Location, error) {
	var out Location
	if err := c.createResource(ctx, locationsPath, "location", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetLocation returns the location with the given UUID.
func (c *Client) GetLocation(ctx context.Context, uuid string) (*Location, error) {
	var out Location
	if err := c.getResource(ctx, locationPath(uuid), "location", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateLocation changes the fields set in req. The panel returns an empty body.
func (c *Client) UpdateLocation(ctx context.Context, uuid string, req UpdateLocationRequest) error {
	return c.do(ctx, http.MethodPatch, locationPath(uuid), nil, req, nil)
}

// DeleteLocation deletes a location. The panel refuses with 409 while nodes are in it.
func (c *Client) DeleteLocation(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, locationPath(uuid), nil, nil, nil)
}

// ListLocations returns one page of locations. search matches names with ILIKE '%search%'
// and, from 8 characters, UUID prefixes. An empty search lists all locations.
func (c *Client) ListLocations(ctx context.Context, page, perPage int, search string) (*Page[Location], error) {
	return listResource[Location](ctx, c, locationsPath, "locations", page, perPage, search)
}

// FindLocationByName returns the location whose name is exactly name.
// It returns an error wrapping ErrNotFound when there is none.
func (c *Client) FindLocationByName(ctx context.Context, name string) (*Location, error) {
	return findByName(ctx, name, c.ListLocations, func(l Location) string { return l.Name })
}

// ErrNotFound is returned by the Find*ByName functions when nothing matches.
var ErrNotFound = fmt.Errorf("not found")

// maxSearchLength is the longest search term the panel accepts.
const maxSearchLength = 128

// findByName walks every page of a list endpoint and returns the item whose name
// equals name. The panel's search is a substring match, so the result is filtered
// here. Names are unique in the panel, so at most one item matches.
func findByName[T any](
	ctx context.Context,
	name string,
	list func(ctx context.Context, page, perPage int, search string) (*Page[T], error),
	nameOf func(T) string,
) (*T, error) {
	search := name
	if len([]rune(search)) > maxSearchLength {
		// The panel rejects longer terms. List everything and filter here instead.
		search = ""
	}

	for page := 1; ; page++ {
		p, err := list(ctx, page, MaxPerPage, search)
		if err != nil {
			return nil, err
		}
		for i := range p.Data {
			if nameOf(p.Data[i]) == name {
				return &p.Data[i], nil
			}
		}
		if len(p.Data) == 0 || int64(page)*p.PerPage >= p.Total {
			return nil, fmt.Errorf("%q: %w", name, ErrNotFound)
		}
	}
}
