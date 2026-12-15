package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Node is AdminApiNode. The panel never returns the node token here.
type Node struct {
	UUID                string               `json:"uuid"`
	Location            NodeLocation         `json:"location"`
	BackupConfiguration *BackupConfiguration `json:"backup_configuration"`
	Name                string               `json:"name"`
	Description         *string              `json:"description"`
	DeploymentEnabled   bool                 `json:"deployment_enabled"`
	MaintenanceEnabled  bool                 `json:"maintenance_enabled"`
	PublicURL           *string              `json:"public_url"`
	URL                 string               `json:"url"`
	SFTPHost            *string              `json:"sftp_host"`
	SFTPPort            int64                `json:"sftp_port"`
	Memory              int64                `json:"memory"`
	Disk                int64                `json:"disk"`
	Created             time.Time            `json:"created"`
}

// NodeLocation holds the fields of the node's location the provider reads.
type NodeLocation struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// BackupConfigurationUUID returns the UUID of the node's backup configuration, or nil.
func (n *Node) BackupConfigurationUUID() *string {
	if n.BackupConfiguration == nil {
		return nil
	}
	return &n.BackupConfiguration.UUID
}

// CreateNodeRequest is the body of POST /api/admin/nodes.
type CreateNodeRequest struct {
	LocationUUID            string  `json:"location_uuid"`
	BackupConfigurationUUID *string `json:"backup_configuration_uuid,omitempty"`
	Name                    string  `json:"name"`
	Description             *string `json:"description,omitempty"`
	DeploymentEnabled       bool    `json:"deployment_enabled"`
	MaintenanceEnabled      bool    `json:"maintenance_enabled"`
	PublicURL               *string `json:"public_url,omitempty"`
	URL                     string  `json:"url"`
	SFTPHost                *string `json:"sftp_host,omitempty"`
	SFTPPort                int64   `json:"sftp_port"`
	Memory                  int64   `json:"memory"`
	Disk                    int64   `json:"disk"`
}

// UpdateNodeRequest is the body of PATCH /api/admin/nodes/{node}.
// Unset fields are left unchanged by the panel. location_uuid, name, url, the
// booleans and the numbers cannot be null.
type UpdateNodeRequest struct {
	LocationUUID            Nullable[string] `json:"location_uuid,omitzero"`
	BackupConfigurationUUID Nullable[string] `json:"backup_configuration_uuid,omitzero"`
	Name                    Nullable[string] `json:"name,omitzero"`
	Description             Nullable[string] `json:"description,omitzero"`
	DeploymentEnabled       Nullable[bool]   `json:"deployment_enabled,omitzero"`
	MaintenanceEnabled      Nullable[bool]   `json:"maintenance_enabled,omitzero"`
	PublicURL               Nullable[string] `json:"public_url,omitzero"`
	URL                     Nullable[string] `json:"url,omitzero"`
	SFTPHost                Nullable[string] `json:"sftp_host,omitzero"`
	SFTPPort                Nullable[int64]  `json:"sftp_port,omitzero"`
	Memory                  Nullable[int64]  `json:"memory,omitzero"`
	Disk                    Nullable[int64]  `json:"disk,omitzero"`
}

const nodesPath = "/api/admin/nodes"

func nodePath(uuid string) string {
	return nodesPath + "/" + url.PathEscape(uuid)
}

// CreateNode creates a node and returns it. The panel makes a new token for it.
func (c *Client) CreateNode(ctx context.Context, req CreateNodeRequest) (*Node, error) {
	var out Node
	if err := c.createResource(ctx, nodesPath, "node", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetNode returns the node with the given UUID.
func (c *Client) GetNode(ctx context.Context, uuid string) (*Node, error) {
	var out Node
	if err := c.getResource(ctx, nodePath(uuid), "node", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateNode changes the fields set in req. The panel returns an empty body.
// Changing url needs the nodes.read-token permission as well as nodes.update.
func (c *Client) UpdateNode(ctx context.Context, uuid string, req UpdateNodeRequest) error {
	return c.do(ctx, http.MethodPatch, nodePath(uuid), nil, req, nil)
}

// DeleteNode deletes a node. The panel refuses with 400 while servers are on it.
func (c *Client) DeleteNode(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, nodePath(uuid), nil, nil, nil)
}

// ListNodes returns one page of nodes. See ListLocations for search.
func (c *Client) ListNodes(ctx context.Context, page, perPage int, search string) (*Page[Node], error) {
	return listResource[Node](ctx, c, nodesPath, "nodes", page, perPage, search)
}

// FindNodeByName returns the node whose name is exactly name.
// It returns an error wrapping ErrNotFound when there is none.
func (c *Client) FindNodeByName(ctx context.Context, name string) (*Node, error) {
	return findByName(ctx, name, c.ListNodes, func(n Node) string { return n.Name })
}

// NodeToken is the credential Wings uses to talk to the panel, as returned by
// GET /api/admin/nodes/{node}/token. Wings sends it as "token_id.token".
type NodeToken struct {
	TokenID string `json:"token_id"`
	Token   string `json:"token"`
}

// GetNodeToken returns the node's token. The panel needs the nodes.read-token
// permission and answers 404 when the node does not exist. The response is not
// wrapped in an envelope.
func (c *Client) GetNodeToken(ctx context.Context, uuid string) (*NodeToken, error) {
	var out NodeToken
	if err := c.do(ctx, http.MethodGet, nodePath(uuid)+"/token", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
