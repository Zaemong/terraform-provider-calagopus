package provider

import (
	"fmt"
	"net/http"
	"time"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

// fakeNodes is the node part of fakePanel. It copies the release-1.2.11 source:
// URLs come back in their WHATWG serialized form, changing url needs
// nodes.read-token, and a node with servers cannot be deleted (400).
type fakeNodes struct {
	nodes       map[string]*client.Node
	nodeServers map[string]int // servers per node UUID
	nodeTokens  map[string]client.NodeToken
	// noReadToken makes the API key lack nodes.read-token.
	noReadToken bool
}

func newFakeNodes() fakeNodes {
	return fakeNodes{nodes: map[string]*client.Node{}, nodeServers: map[string]int{},
		nodeTokens: map[string]client.NodeToken{}}
}

func (f *fakePanel) registerNodes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/nodes", f.listNodes)
	mux.HandleFunc("POST /api/admin/nodes", f.createNode)
	mux.HandleFunc("GET /api/admin/nodes/{uuid}", f.getNode)
	mux.HandleFunc("PATCH /api/admin/nodes/{uuid}", f.patchNode)
	mux.HandleFunc("DELETE /api/admin/nodes/{uuid}", f.deleteNode)
	mux.HandleFunc("GET /api/admin/nodes/{uuid}/token", f.getNodeToken)
}

func nodeName(n *client.Node) string       { return n.Name }
func nodeCreated(n *client.Node) time.Time { return n.Created }

// fakeSerializeURL returns the URL the way the panel serializes it.
func fakeSerializeURL(s string) string {
	if n, ok := normalizeURL(s); ok {
		return n
	}
	return s
}

func fakeSerializeURLPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := fakeSerializeURL(*s)
	return &v
}

func (f *fakePanel) nodeByName(name string) *client.Node {
	var out *client.Node
	f.lock(func() {
		if n := findByName(f.nodes, name, nodeName); n != nil {
			c := *n
			out = &c
		}
	})
	return out
}

// changeNode edits the stored node, as if someone used the panel UI.
func (f *fakePanel) changeNode(name string, fn func(*client.Node)) {
	f.lock(func() {
		if n := findByName(f.nodes, name, nodeName); n != nil {
			fn(n)
		}
	})
}

func (f *fakePanel) addServerToNode(name string, count int) {
	f.lock(func() {
		if n := findByName(f.nodes, name, nodeName); n != nil {
			f.nodeServers[n.UUID] += count
		}
	})
}

func (f *fakePanel) nodeLocation(w http.ResponseWriter, uuid string) (client.NodeLocation, bool) {
	l, ok := f.locations[uuid]
	if !ok {
		writeError(w, http.StatusNotFound, "location not found")
		return client.NodeLocation{}, false
	}
	return client.NodeLocation{UUID: l.UUID, Name: l.Name}, true
}

func (f *fakePanel) listNodes(w http.ResponseWriter, r *http.Request) {
	writePage(w, r, "nodes", f.nodes, nodeName, nodeCreated, func(n *client.Node) any { return n })
}

func (f *fakePanel) createNode(w http.ResponseWriter, r *http.Request) {
	var req client.CreateNodeRequest
	if !decode(w, r, &req) {
		return
	}
	if nameTaken(f.nodes, req.Name, "", nodeName) {
		writeError(w, http.StatusConflict, "node with name already exists")
		return
	}
	loc, ok := f.nodeLocation(w, req.LocationUUID)
	if !ok {
		return
	}
	id, created := f.newUUID()
	n := &client.Node{
		UUID: id, Location: loc, Name: req.Name, Description: req.Description,
		DeploymentEnabled: req.DeploymentEnabled, MaintenanceEnabled: req.MaintenanceEnabled,
		PublicURL: fakeSerializeURLPtr(req.PublicURL), URL: fakeSerializeURL(req.URL),
		SFTPHost: req.SFTPHost, SFTPPort: req.SFTPPort, Memory: req.Memory, Disk: req.Disk,
		Created: created,
	}
	if req.BackupConfigurationUUID != nil {
		n.BackupConfiguration = &client.BackupConfiguration{UUID: *req.BackupConfigurationUUID, Name: "backup"}
	}
	f.nodes[id] = n
	f.nodeTokens[id] = client.NodeToken{TokenID: fmt.Sprintf("tokenid%09d", f.nextID), Token: fmt.Sprintf("secret%058d", f.nextID)}
	writeJSON(w, map[string]any{"node": n})
}

func (f *fakePanel) getNode(w http.ResponseWriter, r *http.Request) {
	if n, ok := lookup(w, r, f.nodes, "node"); ok {
		writeJSON(w, map[string]any{"node": n})
	}
}

func (f *fakePanel) patchNode(w http.ResponseWriter, r *http.Request) {
	n, ok := lookup(w, r, f.nodes, "node")
	var req client.UpdateNodeRequest
	if !ok || !decode(w, r, &req) {
		return
	}
	if u, ok := req.URL.Get(); ok && fakeSerializeURL(u) != n.URL && f.noReadToken {
		writeError(w, http.StatusForbidden, "you do not have permission to perform this action")
		return
	}
	if name, ok := req.Name.Get(); ok {
		if nameTaken(f.nodes, name, n.UUID, nodeName) {
			writeError(w, http.StatusConflict, "node with name already exists")
			return
		}
	}
	if v, ok := req.LocationUUID.Get(); ok {
		loc, ok := f.nodeLocation(w, v)
		if !ok {
			return
		}
		n.Location = loc
	}
	if !req.BackupConfigurationUUID.IsZero() {
		if v, ok := req.BackupConfigurationUUID.Get(); ok {
			n.BackupConfiguration = &client.BackupConfiguration{UUID: v, Name: "backup"}
		} else {
			n.BackupConfiguration = nil
		}
	}
	if v, ok := req.Name.Get(); ok {
		n.Name = v
	}
	applyNullable(req.Description, &n.Description)
	if v, ok := req.DeploymentEnabled.Get(); ok {
		n.DeploymentEnabled = v
	}
	if v, ok := req.MaintenanceEnabled.Get(); ok {
		n.MaintenanceEnabled = v
	}
	if !req.PublicURL.IsZero() {
		v, _ := req.PublicURL.Get()
		applyNullable(req.PublicURL, &n.PublicURL)
		if n.PublicURL != nil {
			s := fakeSerializeURL(v)
			n.PublicURL = &s
		}
	}
	if v, ok := req.URL.Get(); ok {
		n.URL = fakeSerializeURL(v)
	}
	applyNullable(req.SFTPHost, &n.SFTPHost)
	if v, ok := req.SFTPPort.Get(); ok {
		n.SFTPPort = v
	}
	if v, ok := req.Memory.Get(); ok {
		n.Memory = v
	}
	if v, ok := req.Disk.Get(); ok {
		n.Disk = v
	}
	writeJSON(w, map[string]any{})
}

func (f *fakePanel) deleteNode(w http.ResponseWriter, r *http.Request) {
	n, ok := lookup(w, r, f.nodes, "node")
	if !ok {
		return
	}
	if f.nodeServers[n.UUID] > 0 {
		writeError(w, http.StatusBadRequest, "node has servers, cannot delete")
		return
	}
	delete(f.nodes, n.UUID)
	delete(f.nodeTokens, n.UUID)
	writeJSON(w, map[string]any{})
}

// getNodeToken answers like token.rs: nodes.read-token, then the token unwrapped.
func (f *fakePanel) getNodeToken(w http.ResponseWriter, r *http.Request) {
	n, ok := lookup(w, r, f.nodes, "node")
	if !ok {
		return
	}
	if f.noReadToken {
		writeError(w, http.StatusForbidden, "you do not have permission to perform this action")
		return
	}
	writeJSON(w, f.nodeTokens[n.UUID])
}

// locationHasNodes is checked by deleteLocation, like the panel's 409.
func (f *fakePanel) locationHasNodes(uuid string) bool {
	for _, n := range f.nodes {
		if n.Location.UUID == uuid {
			return true
		}
	}
	return false
}
