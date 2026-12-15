package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Allocation is AdminApiNodeAllocation: one IP and port on a node.
type Allocation struct {
	UUID    string     `json:"uuid"`
	Server  *ServerRef `json:"server"`
	IP      string     `json:"ip"`
	IPAlias *string    `json:"ip_alias"`
	Port    int64      `json:"port"`
	Created time.Time  `json:"created"`
}

// ServerRef holds the fields of a server the provider reads where the panel
// embeds a whole server object.
type ServerRef struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// ServerUUID returns the UUID of the server the allocation is assigned to, or nil.
func (a *Allocation) ServerUUID() *string {
	if a.Server == nil {
		return nil
	}
	return &a.Server.UUID
}

// CreateAllocationsRequest is the body of POST /api/admin/nodes/{node}/allocations.
// The panel skips ports that already exist on the IP.
type CreateAllocationsRequest struct {
	IP      string  `json:"ip"`
	IPAlias *string `json:"ip_alias,omitempty"`
	Ports   []int64 `json:"ports"`
}

type allocationSelector struct {
	Type  string   `json:"type"`
	UUIDs []string `json:"uuids"`
}

func selectUUIDs(uuids []string) allocationSelector {
	return allocationSelector{Type: "uuids", UUIDs: uuids}
}

func allocationsPath(node string) string {
	return nodePath(node) + "/allocations"
}

// ListAllocations returns every allocation on the node, following the pages.
// An empty ip returns the allocations on every IP.
func (c *Client) ListAllocations(ctx context.Context, node, ip string) ([]Allocation, error) {
	var all []Allocation
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("per_page", strconv.Itoa(MaxPerPage))
		if ip != "" {
			q.Set("ip", ip)
		}
		var out Page[Allocation]
		if err := c.doEnveloped(ctx, http.MethodGet, allocationsPath(node), q, nil, "allocations", &out); err != nil {
			return nil, err
		}
		all = append(all, out.Data...)
		if len(out.Data) == 0 || int64(len(all)) >= out.Total {
			return all, nil
		}
	}
}

// CreateAllocations creates one allocation per port and returns how many it made.
func (c *Client) CreateAllocations(ctx context.Context, node string, req CreateAllocationsRequest) (int64, error) {
	var out struct {
		Created int64 `json:"created"`
	}
	if err := c.do(ctx, http.MethodPost, allocationsPath(node), nil, req, &out); err != nil {
		return 0, err
	}
	return out.Created, nil
}

// UpdateAllocations moves the allocations to ip and sets their alias when ipAlias
// is set. It returns how many it skipped because the port is taken on the new IP.
func (c *Client) UpdateAllocations(ctx context.Context, node string, uuids []string, ip string, ipAlias Nullable[string]) (int64, error) {
	body := struct {
		Selector allocationSelector `json:"selector"`
		IP       string             `json:"ip"`
		IPAlias  Nullable[string]   `json:"ip_alias,omitzero"`
	}{selectUUIDs(uuids), ip, ipAlias}
	var out struct {
		Updated int64 `json:"updated"`
		Skipped int64 `json:"skipped"`
	}
	if err := c.do(ctx, http.MethodPatch, allocationsPath(node), nil, body, &out); err != nil {
		return 0, err
	}
	return out.Skipped, nil
}

// DeleteAllocations deletes the allocations that no server uses and returns how
// many it skipped. The panel answers 409 when every one of them is in use.
func (c *Client) DeleteAllocations(ctx context.Context, node string, uuids []string) (int64, error) {
	body := struct {
		Selector allocationSelector `json:"selector"`
		Force    bool               `json:"force"`
	}{selectUUIDs(uuids), false}
	var out struct {
		Deleted int64 `json:"deleted"`
		Skipped int64 `json:"skipped"`
	}
	if err := c.do(ctx, http.MethodDelete, allocationsPath(node), nil, body, &out); err != nil {
		return 0, err
	}
	return out.Skipped, nil
}
