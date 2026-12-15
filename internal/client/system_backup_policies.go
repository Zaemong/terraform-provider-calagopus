package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// SystemBackupPolicy is AdminApiSystemBackupPolicy. The total_* counts tell how
// many targets of each type the policy has.
type SystemBackupPolicy struct {
	UUID                    string               `json:"uuid"`
	BackupConfiguration     *BackupConfiguration `json:"backup_configuration"`
	Name                    string               `json:"name"`
	Description             *string              `json:"description"`
	Enabled                 bool                 `json:"enabled"`
	Kind                    string               `json:"kind"`
	Cron                    string               `json:"cron"`
	Retention               BackupRetention      `json:"retention"`
	Parallelism             int64                `json:"parallelism"`
	TotalNodes              int64                `json:"total_nodes"`
	TotalDatabaseAgentHosts int64                `json:"total_database_agent_hosts"`
	TotalLocations          int64                `json:"total_locations"`
	TotalServers            int64                `json:"total_servers"`
	TotalBackups            int64                `json:"total_backups"`
	Created                 time.Time            `json:"created"`
}

// BackupConfigurationUUID returns the UUID of the policy's backup configuration, or nil.
func (p *SystemBackupPolicy) BackupConfigurationUUID() *string {
	if p.BackupConfiguration == nil {
		return nil
	}
	return &p.BackupConfiguration.UUID
}

// BackupRetention is BackupRetention: how many backups to keep. 0 means no
// limit for that rule, and all zeros keep every backup.
type BackupRetention struct {
	Count   int64 `json:"count"`
	Days    int64 `json:"days"`
	Daily   int64 `json:"daily"`
	Weekly  int64 `json:"weekly"`
	Monthly int64 `json:"monthly"`
	Yearly  int64 `json:"yearly"`
}

// SystemBackupPolicyRequest is the body of POST /api/admin/system-backup-policies.
type SystemBackupPolicyRequest struct {
	Name                    string          `json:"name"`
	Description             *string         `json:"description"`
	BackupConfigurationUUID *string         `json:"backup_configuration_uuid"`
	Enabled                 bool            `json:"enabled"`
	Kind                    string          `json:"kind"`
	Cron                    string          `json:"cron"`
	Retention               BackupRetention `json:"retention"`
	Parallelism             int64           `json:"parallelism"`
}

// SystemBackupPolicyUpdate is the body of PATCH. The panel cannot change kind;
// a null description or backup configuration clears it.
type SystemBackupPolicyUpdate struct {
	Name                    string           `json:"name"`
	Description             Nullable[string] `json:"description,omitzero"`
	BackupConfigurationUUID Nullable[string] `json:"backup_configuration_uuid,omitzero"`
	Enabled                 bool             `json:"enabled"`
	Cron                    string           `json:"cron"`
	Retention               BackupRetention  `json:"retention"`
	Parallelism             int64            `json:"parallelism"`
}

const systemBackupPoliciesPath = "/api/admin/system-backup-policies"

func systemBackupPolicyPath(uuid string) string {
	return systemBackupPoliciesPath + "/" + url.PathEscape(uuid)
}

func (c *Client) CreateSystemBackupPolicy(ctx context.Context, req SystemBackupPolicyRequest) (*SystemBackupPolicy, error) {
	var out SystemBackupPolicy
	if err := c.createResource(ctx, systemBackupPoliciesPath, "system_backup_policy", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetSystemBackupPolicy(ctx context.Context, uuid string) (*SystemBackupPolicy, error) {
	var out SystemBackupPolicy
	if err := c.getResource(ctx, systemBackupPolicyPath(uuid), "system_backup_policy", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateSystemBackupPolicy(ctx context.Context, uuid string, req SystemBackupPolicyUpdate) error {
	return c.do(ctx, http.MethodPatch, systemBackupPolicyPath(uuid), nil, req, nil)
}

// DeleteSystemBackupPolicy deletes the policy. With deleteBackups the panel also
// deletes the backups the policy made, in the background. The panel requires a
// JSON body here.
func (c *Client) DeleteSystemBackupPolicy(ctx context.Context, uuid string, deleteBackups bool) error {
	return c.do(ctx, http.MethodDelete, systemBackupPolicyPath(uuid), nil,
		map[string]bool{"delete_backups": deleteBackups}, nil)
}

func (c *Client) ListSystemBackupPolicies(ctx context.Context, page, perPage int, search string) (*Page[SystemBackupPolicy], error) {
	return listResource[SystemBackupPolicy](ctx, c, systemBackupPoliciesPath, "system_backup_policies", page, perPage, search)
}

func (c *Client) FindSystemBackupPolicyByName(ctx context.Context, name string) (*SystemBackupPolicy, error) {
	return findByName(ctx, name, c.ListSystemBackupPolicies, func(p SystemBackupPolicy) string { return p.Name })
}

// SystemBackupPolicyTarget is a type of target a policy backs up: the servers of
// a location or node, single servers, or the databases of a database agent host.
type SystemBackupPolicyTarget struct {
	path    string // sub-route, such as "locations"
	key     string // object key in the list response and singular name, such as "location"
	listKey string // envelope key of the list response, such as "locations"
}

var (
	PolicyLocations          = SystemBackupPolicyTarget{"locations", "location", "locations"}
	PolicyNodes              = SystemBackupPolicyTarget{"nodes", "node", "nodes"}
	PolicyServers            = SystemBackupPolicyTarget{"servers", "server", "servers"}
	PolicyDatabaseAgentHosts = SystemBackupPolicyTarget{"database-agent-hosts", "database_agent_host", "database_agent_hosts"}
)

func policyTargetsPath(policy string, t SystemBackupPolicyTarget) string {
	return systemBackupPolicyPath(policy) + "/" + t.path
}

// AddSystemBackupPolicyTarget attaches a target. The panel answers 409 if it is
// attached already, 400 if it does not exist, and 417 for nodes on a database
// policy or database agent hosts on a server policy.
func (c *Client) AddSystemBackupPolicyTarget(ctx context.Context, policy string, t SystemBackupPolicyTarget, uuid string) error {
	return c.do(ctx, http.MethodPost, policyTargetsPath(policy, t), nil,
		map[string]string{t.key + "_uuid": uuid}, nil)
}

// RemoveSystemBackupPolicyTarget detaches a target. The panel answers 404 if it
// is not attached.
func (c *Client) RemoveSystemBackupPolicyTarget(ctx context.Context, policy string, t SystemBackupPolicyTarget, uuid string) error {
	return c.do(ctx, http.MethodDelete, policyTargetsPath(policy, t)+"/"+url.PathEscape(uuid), nil, nil, nil)
}

// SystemBackupPolicyTargets returns the UUIDs of the targets of one type.
func (c *Client) SystemBackupPolicyTargets(ctx context.Context, policy string, t SystemBackupPolicyTarget) ([]string, error) {
	var all []string
	seen := 0
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("per_page", strconv.Itoa(MaxPerPage))
		var out Page[map[string]json.RawMessage]
		if err := c.doEnveloped(ctx, http.MethodGet, policyTargetsPath(policy, t), q, nil, t.listKey, &out); err != nil {
			return nil, err
		}
		for _, l := range out.Data {
			var target struct {
				UUID string `json:"uuid"`
			}
			if err := json.Unmarshal(l[t.key], &target); err != nil {
				return nil, fmt.Errorf("GET %s: decode %q: %w", policyTargetsPath(policy, t), t.key, err)
			}
			all = append(all, target.UUID)
		}
		seen += len(out.Data)
		if len(out.Data) == 0 || int64(seen) >= out.Total {
			return all, nil
		}
	}
}
