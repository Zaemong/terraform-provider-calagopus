package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Server holds the fields of AdminApiServer the provider reads. The panel
// embeds whole node, owner, egg and backup configuration objects; only their
// UUIDs are kept.
type Server struct {
	UUID                        string              `json:"uuid"`
	UUIDShort                   string              `json:"uuid_short"`
	ExternalID                  *string             `json:"external_id"`
	Allocation                  *ServerAllocation   `json:"allocation"`
	Node                        uuidRef             `json:"node"`
	Owner                       uuidRef             `json:"owner"`
	Egg                         uuidRef             `json:"egg"`
	BackupConfiguration         *uuidRef            `json:"backup_configuration"`
	Status                      *string             `json:"status"`
	IsSuspended                 bool                `json:"is_suspended"`
	IsTransferring              bool                `json:"is_transferring"`
	Name                        string              `json:"name"`
	Description                 *string             `json:"description"`
	Limits                      ServerLimits        `json:"limits"`
	PinnedCPUs                  []int64             `json:"pinned_cpus"`
	FeatureLimits               ServerFeatureLimits `json:"feature_limits"`
	Startup                     string              `json:"startup"`
	Image                       string              `json:"image"`
	Labels                      map[string]string   `json:"labels"`
	AutoKill                    ServerAutoKill      `json:"auto_kill"`
	AutoStartBehavior           string              `json:"auto_start_behavior"`
	Timezone                    *string             `json:"timezone"`
	Trash                       *ServerTrash        `json:"trash"`
	HugepagesPassthroughEnabled bool                `json:"hugepages_passthrough_enabled"`
	KVMPassthroughEnabled       bool                `json:"kvm_passthrough_enabled"`
	Created                     time.Time           `json:"created"`
}

type uuidRef struct {
	UUID string `json:"uuid"`
}

// BackupConfigurationUUID returns the UUID of the server's backup configuration, or nil.
func (s *Server) BackupConfigurationUUID() *string {
	if s.BackupConfiguration == nil {
		return nil
	}
	return &s.BackupConfiguration.UUID
}

type ServerLimits struct {
	CPU            int64            `json:"cpu"`
	Memory         int64            `json:"memory"`
	MemoryOverhead int64            `json:"memory_overhead"`
	Swap           int64            `json:"swap"`
	Disk           int64            `json:"disk"`
	IOWeight       *int64           `json:"io_weight"`
	Bandwidth      *ServerBandwidth `json:"bandwidth,omitempty"`
}

type ServerBandwidth struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
}

type ServerFeatureLimits struct {
	Allocations int64 `json:"allocations"`
	Databases   int64 `json:"databases"`
	Backups     int64 `json:"backups"`
	Schedules   int64 `json:"schedules"`
}

type ServerAutoKill struct {
	Enabled bool  `json:"enabled"`
	Seconds int64 `json:"seconds"`
}

type ServerTrash struct {
	Retention      int64 `json:"retention"`
	UsageThreshold int64 `json:"usage_threshold"`
}

// ServerAllocation is ApiServerAllocation. Its UUID is the server's link to a
// node allocation, not the node allocation's UUID; IP and port identify it.
type ServerAllocation struct {
	UUID      string  `json:"uuid"`
	IP        string  `json:"ip"`
	IPAlias   *string `json:"ip_alias"`
	Port      int64   `json:"port"`
	IsPrimary bool    `json:"is_primary"`
}

type ServerVariableValue struct {
	EnvVariable string `json:"env_variable"`
	Value       string `json:"value"`
}

// ServerVariable is ApiServerVariable.
type ServerVariable struct {
	EnvVariable  string  `json:"env_variable"`
	DefaultValue *string `json:"default_value"`
	Value        string  `json:"value"`
	IsSecret     bool    `json:"is_secret"`
}

// CreateServerRequest is the body of POST /api/admin/servers.
type CreateServerRequest struct {
	NodeUUID                    string                `json:"node_uuid"`
	OwnerUUID                   string                `json:"owner_uuid"`
	EggUUID                     string                `json:"egg_uuid"`
	BackupConfigurationUUID     *string               `json:"backup_configuration_uuid"`
	AllocationUUID              *string               `json:"allocation_uuid"`
	AllocationUUIDs             []string              `json:"allocation_uuids"`
	StartOnCompletion           bool                  `json:"start_on_completion"`
	SkipInstaller               bool                  `json:"skip_installer"`
	ExternalID                  *string               `json:"external_id"`
	Name                        string                `json:"name"`
	Description                 *string               `json:"description"`
	Limits                      ServerLimits          `json:"limits"`
	PinnedCPUs                  []int64               `json:"pinned_cpus"`
	Startup                     string                `json:"startup"`
	Image                       string                `json:"image"`
	Labels                      map[string]string     `json:"labels"`
	Timezone                    *string               `json:"timezone"`
	Trash                       *ServerTrash          `json:"trash"`
	HugepagesPassthroughEnabled bool                  `json:"hugepages_passthrough_enabled"`
	KVMPassthroughEnabled       bool                  `json:"kvm_passthrough_enabled"`
	FeatureLimits               ServerFeatureLimits   `json:"feature_limits"`
	Variables                   []ServerVariableValue `json:"variables"`
}

// UpdateServerRequest is the body of PATCH /api/admin/servers/{server}. Fields
// left at their zero value are not sent.
type UpdateServerRequest struct {
	OwnerUUID                   *string               `json:"owner_uuid,omitempty"`
	EggUUID                     *string               `json:"egg_uuid,omitempty"`
	BackupConfigurationUUID     Nullable[string]      `json:"backup_configuration_uuid,omitzero"`
	Suspended                   *bool                 `json:"suspended,omitempty"`
	ExternalID                  Nullable[string]      `json:"external_id,omitzero"`
	Name                        *string               `json:"name,omitempty"`
	Description                 Nullable[string]      `json:"description,omitzero"`
	Limits                      *ServerLimits         `json:"limits,omitempty"`
	PinnedCPUs                  *[]int64              `json:"pinned_cpus,omitempty"`
	Startup                     *string               `json:"startup,omitempty"`
	Image                       *string               `json:"image,omitempty"`
	Labels                      *map[string]string    `json:"labels,omitempty"`
	AutoKill                    *ServerAutoKill       `json:"auto_kill,omitempty"`
	AutoStartBehavior           *string               `json:"auto_start_behavior,omitempty"`
	Timezone                    Nullable[string]      `json:"timezone,omitzero"`
	Trash                       Nullable[ServerTrash] `json:"trash,omitzero"`
	HugepagesPassthroughEnabled *bool                 `json:"hugepages_passthrough_enabled,omitempty"`
	KVMPassthroughEnabled       *bool                 `json:"kvm_passthrough_enabled,omitempty"`
	FeatureLimits               *ServerFeatureLimits  `json:"feature_limits,omitempty"`
}

const serversPath = "/api/admin/servers"

func serverPath(uuid string) string {
	return serversPath + "/" + url.PathEscape(uuid)
}

func (c *Client) CreateServer(ctx context.Context, req CreateServerRequest) (*Server, error) {
	var out Server
	if err := c.createResource(ctx, serversPath, "server", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetServer(ctx context.Context, uuid string) (*Server, error) {
	var out Server
	if err := c.getResource(ctx, serverPath(uuid), "server", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateServer(ctx context.Context, uuid string, req UpdateServerRequest) error {
	return c.do(ctx, http.MethodPatch, serverPath(uuid), nil, req, nil)
}

// DeleteServer deletes the server on its node and in the panel. With force the
// panel goes on when the node or a database host fails.
func (c *Client) DeleteServer(ctx context.Context, uuid string, force, deleteBackups bool) error {
	body := map[string]bool{"force": force, "delete_backups": deleteBackups}
	return c.do(ctx, http.MethodDelete, serverPath(uuid), nil, body, nil)
}

// ListServerAllocations returns every allocation of the server.
func (c *Client) ListServerAllocations(ctx context.Context, server string) ([]ServerAllocation, error) {
	var all []ServerAllocation
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("per_page", strconv.Itoa(MaxPerPage))
		var out Page[ServerAllocation]
		if err := c.doEnveloped(ctx, http.MethodGet, serverPath(server)+"/allocations", q, nil, "allocations", &out); err != nil {
			return nil, err
		}
		all = append(all, out.Data...)
		if len(out.Data) == 0 || int64(len(all)) >= out.Total {
			return all, nil
		}
	}
}

// AddServerAllocation assigns a node allocation to the server.
func (c *Client) AddServerAllocation(ctx context.Context, server, nodeAllocation string) error {
	return c.do(ctx, http.MethodPost, serverPath(server)+"/allocations", nil,
		map[string]string{"allocation_uuid": nodeAllocation}, nil)
}

// SetServerAllocationPrimary makes a server allocation the primary one, or
// clears the primary allocation when primary is false.
func (c *Client) SetServerAllocationPrimary(ctx context.Context, server, serverAllocation string, primary bool) error {
	return c.do(ctx, http.MethodPatch, serverPath(server)+"/allocations/"+url.PathEscape(serverAllocation), nil,
		map[string]bool{"primary": primary}, nil)
}

// RemoveServerAllocation takes a server allocation away from the server.
func (c *Client) RemoveServerAllocation(ctx context.Context, server, serverAllocation string) error {
	return c.do(ctx, http.MethodDelete, serverPath(server)+"/allocations/"+url.PathEscape(serverAllocation), nil, nil, nil)
}

func (c *Client) ListServerVariables(ctx context.Context, server string) ([]ServerVariable, error) {
	var out []ServerVariable
	if err := c.doEnveloped(ctx, http.MethodGet, serverPath(server)+"/variables", nil, nil, "variables", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetServerVariables sets the given variables and leaves the others alone.
func (c *Client) SetServerVariables(ctx context.Context, server string, vars []ServerVariableValue) error {
	return c.do(ctx, http.MethodPut, serverPath(server)+"/variables", nil,
		map[string][]ServerVariableValue{"variables": vars}, nil)
}
