package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// DatabaseHost is AdminApiDatabaseHost. The panel hides the password, and the
// whole connection string.
type DatabaseHost struct {
	UUID               string              `json:"uuid"`
	Name               string              `json:"name"`
	DeploymentEnabled  bool                `json:"deployment_enabled"`
	MaintenanceEnabled bool                `json:"maintenance_enabled"`
	Type               string              `json:"type"`
	PublicHost         *string             `json:"public_host"`
	PublicPort         *int64              `json:"public_port"`
	Credentials        DatabaseCredentials `json:"credentials"`
	Created            time.Time           `json:"created"`
}

// DatabaseCredentials is DatabaseCredentials: type is connection_string or
// details.
type DatabaseCredentials struct {
	Type             string  `json:"type"`
	ConnectionString *string `json:"connection_string,omitempty"`
	Host             *string `json:"host,omitempty"`
	Port             *int64  `json:"port,omitempty"`
	Username         *string `json:"username,omitempty"`
	Password         *string `json:"password,omitempty"`
}

// DatabaseHostRequest is the body of POST /api/admin/database-hosts and of
// PATCH, where type is ignored and credentials may be left out.
type DatabaseHostRequest struct {
	Name               string               `json:"name"`
	Type               string               `json:"type,omitempty"`
	DeploymentEnabled  bool                 `json:"deployment_enabled"`
	MaintenanceEnabled bool                 `json:"maintenance_enabled"`
	PublicHost         *string              `json:"public_host"`
	PublicPort         *int64               `json:"public_port"`
	Credentials        *DatabaseCredentials `json:"credentials,omitempty"`
}

const databaseHostsPath = "/api/admin/database-hosts"

func databaseHostPath(uuid string) string {
	return databaseHostsPath + "/" + url.PathEscape(uuid)
}

func (c *Client) CreateDatabaseHost(ctx context.Context, req DatabaseHostRequest) (*DatabaseHost, error) {
	var out DatabaseHost
	if err := c.createResource(ctx, databaseHostsPath, "database_host", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetDatabaseHost(ctx context.Context, uuid string) (*DatabaseHost, error) {
	var out DatabaseHost
	if err := c.getResource(ctx, databaseHostPath(uuid), "database_host", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateDatabaseHost(ctx context.Context, uuid string, req DatabaseHostRequest) error {
	req.Type = ""
	return c.do(ctx, http.MethodPatch, databaseHostPath(uuid), nil, req, nil)
}

// DeleteDatabaseHost deletes the host. With force the panel first deletes the
// databases on it.
func (c *Client) DeleteDatabaseHost(ctx context.Context, uuid string, force bool) error {
	return c.do(ctx, http.MethodDelete, databaseHostPath(uuid), nil, map[string]bool{"force": force}, nil)
}

func (c *Client) ListDatabaseHosts(ctx context.Context, page, perPage int, search string) (*Page[DatabaseHost], error) {
	return listResource[DatabaseHost](ctx, c, databaseHostsPath, "database_hosts", page, perPage, search)
}

func (c *Client) FindDatabaseHostByName(ctx context.Context, name string) (*DatabaseHost, error) {
	return findByName(ctx, name, c.ListDatabaseHosts, func(h DatabaseHost) string { return h.Name })
}

// DatabaseHostParent is a location or a node, which database hosts are linked to.
type DatabaseHostParent string

const (
	LocationDatabaseHosts DatabaseHostParent = "locations"
	NodeDatabaseHosts     DatabaseHostParent = "nodes"
)

func linkedDatabaseHostsPath(parent DatabaseHostParent, uuid string) string {
	return "/api/admin/" + string(parent) + "/" + url.PathEscape(uuid) + "/database-hosts"
}

// LinkDatabaseHost lets servers of a location or node use the database host.
func (c *Client) LinkDatabaseHost(ctx context.Context, parent DatabaseHostParent, uuid, host string) error {
	return c.do(ctx, http.MethodPost, linkedDatabaseHostsPath(parent, uuid), nil,
		map[string]string{"database_host_uuid": host}, nil)
}

func (c *Client) UnlinkDatabaseHost(ctx context.Context, parent DatabaseHostParent, uuid, host string) error {
	return c.do(ctx, http.MethodDelete, linkedDatabaseHostsPath(parent, uuid)+"/"+url.PathEscape(host), nil, nil, nil)
}

// LinkedDatabaseHosts returns the UUIDs of the database hosts linked to a location or node.
func (c *Client) LinkedDatabaseHosts(ctx context.Context, parent DatabaseHostParent, uuid string) ([]string, error) {
	type link struct {
		DatabaseHost struct {
			UUID string `json:"uuid"`
		} `json:"database_host"`
	}
	var all []string
	seen := 0
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("per_page", strconv.Itoa(MaxPerPage))
		var out Page[link]
		if err := c.doEnveloped(ctx, http.MethodGet, linkedDatabaseHostsPath(parent, uuid), q, nil, "database_hosts", &out); err != nil {
			return nil, err
		}
		for _, l := range out.Data {
			all = append(all, l.DatabaseHost.UUID)
		}
		seen += len(out.Data)
		if len(out.Data) == 0 || int64(seen) >= out.Total {
			return all, nil
		}
	}
}
