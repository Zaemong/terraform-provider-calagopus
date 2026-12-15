package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

const fakeAPIKey = "fake-api-key"

// censored is what the panel returns in place of a secret.
const censored = "********"

// fakePanel is an in-memory stand-in for the parts of the panel API the provider uses.
// It copies the behaviour checked in the release-1.2.11 source (see docs/design.md):
// responses wrapped in the resource name, 409 on duplicate names, PATCH that tells
// a missing field from null, substring search on names, censored secrets, and the
// rules for deleting nests.
//
// It lets the provider tests run without a panel. It is not a replacement for
// acceptance tests against a real panel.
type fakePanel struct {
	t   *testing.T
	srv *httptest.Server

	mu              sync.Mutex
	nextID          int
	locations       map[string]*client.Location
	roles           map[string]*client.Role
	nests           map[string]*client.Nest
	nestEggs        map[string]int // eggs per nest UUID
	eggRepositories map[string]*fakeEggRepository
	fakeNodes

	settings client.Settings // see fake_settings_test.go
	auth     fakeAuth
}

// fakeEggRepository keeps the real secrets next to what the API returns.
type fakeEggRepository struct {
	client.EggRepository
	secrets client.EggRepositoryCredentials
}

func newFakePanel(t *testing.T) *fakePanel {
	f := &fakePanel{
		t:               t,
		locations:       map[string]*client.Location{},
		roles:           map[string]*client.Role{},
		nests:           map[string]*client.Nest{},
		nestEggs:        map[string]int{},
		eggRepositories: map[string]*fakeEggRepository{},
		fakeNodes:       newFakeNodes(),
		settings:        defaultSettings(t),
		auth:            newFakeAuth(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/admin/locations", f.listLocations)
	mux.HandleFunc("POST /api/admin/locations", f.createLocation)
	mux.HandleFunc("GET /api/admin/locations/{uuid}", f.getLocation)
	mux.HandleFunc("PATCH /api/admin/locations/{uuid}", f.patchLocation)
	mux.HandleFunc("DELETE /api/admin/locations/{uuid}", f.deleteLocation)

	mux.HandleFunc("GET /api/admin/roles", f.listRoles)
	mux.HandleFunc("POST /api/admin/roles", f.createRole)
	mux.HandleFunc("GET /api/admin/roles/{uuid}", f.getRole)
	mux.HandleFunc("PATCH /api/admin/roles/{uuid}", f.patchRole)
	mux.HandleFunc("DELETE /api/admin/roles/{uuid}", f.deleteRole)

	mux.HandleFunc("GET /api/admin/nests", f.listNests)
	mux.HandleFunc("POST /api/admin/nests", f.createNest)
	mux.HandleFunc("GET /api/admin/nests/{uuid}", f.getNest)
	mux.HandleFunc("PATCH /api/admin/nests/{uuid}", f.patchNest)
	mux.HandleFunc("DELETE /api/admin/nests/{uuid}", f.deleteNest)

	mux.HandleFunc("GET /api/admin/egg-repositories", f.listEggRepositories)
	mux.HandleFunc("POST /api/admin/egg-repositories", f.createEggRepository)
	mux.HandleFunc("GET /api/admin/egg-repositories/{uuid}", f.getEggRepository)
	mux.HandleFunc("PATCH /api/admin/egg-repositories/{uuid}", f.patchEggRepository)
	mux.HandleFunc("DELETE /api/admin/egg-repositories/{uuid}", f.deleteEggRepository)

	f.registerNodes(mux)

	mux.HandleFunc("GET /api/admin/settings", f.getSettings)
	mux.HandleFunc("PUT /api/admin/settings", f.putSettings)
	mux.HandleFunc("POST /api/auth/login", f.login)
	mux.HandleFunc("POST /api/auth/login/checkpoint", f.checkpoint)

	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		// The scope header is internal to the fake: handlers read it to tell an
		// API key from a session.
		r.Header.Del(scopeHeader)
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/auth/"):
		case r.Header.Get("Authorization") == "Bearer "+fakeAPIKey:
			r.Header.Set(scopeHeader, "api_key")
		case f.auth.validSession(r):
			r.Header.Set(scopeHeader, "session")
		default:
			writeError(w, http.StatusUnauthorized, "invalid authorization header")
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePanel) URL() string { return f.srv.URL }

func (f *fakePanel) newUUID() (string, time.Time) {
	f.nextID++
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", f.nextID),
		time.Date(2026, 12, 12, 0, 0, f.nextID, 0, time.UTC)
}

// lock runs fn with the panel locked, for test code that changes the panel directly,
// as if someone used the panel UI.
func (f *fakePanel) lock(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

// --- generic helpers ---

func findByName[T any](m map[string]*T, name string, nameOf func(*T) string) *T {
	for _, v := range m {
		if nameOf(v) == name {
			return v
		}
	}
	return nil
}

func nameTaken[T any](m map[string]*T, name, exceptUUID string, nameOf func(*T) string) bool {
	for id, v := range m {
		if nameOf(v) == name && id != exceptUUID {
			return true
		}
	}
	return false
}

// writePage serves a list endpoint like the panel: case-insensitive substring
// search on the name, sorted by creation time, paged with per_page at most 100.
func writePage[T any](w http.ResponseWriter, r *http.Request, key string, m map[string]*T,
	nameOf func(*T) string, createdOf func(*T) time.Time, view func(*T) any) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	perPage, _ := strconv.Atoi(q.Get("per_page"))
	if page < 1 || perPage < 1 || perPage > client.MaxPerPage {
		writeError(w, http.StatusBadRequest, "invalid pagination")
		return
	}
	search := strings.ToLower(q.Get("search"))

	var matched []*T
	for _, v := range m {
		if strings.Contains(strings.ToLower(nameOf(v)), search) {
			matched = append(matched, v)
		}
	}
	slices.SortFunc(matched, func(a, b *T) int { return createdOf(a).Compare(createdOf(b)) })
	start := min((page-1)*perPage, len(matched))
	end := min(start+perPage, len(matched))
	data := make([]any, 0, end-start)
	for _, v := range matched[start:end] {
		data = append(data, view(v))
	}
	writeJSON(w, map[string]any{key: map[string]any{
		"total": len(matched), "per_page": perPage, "page": page, "data": data,
	}})
}

func lookup[T any](w http.ResponseWriter, r *http.Request, m map[string]*T, kind string) (*T, bool) {
	v, ok := m[r.PathValue("uuid")]
	if !ok {
		writeError(w, http.StatusNotFound, kind+" not found")
	}
	return v, ok
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

// applyNullable copies a PATCH field into dst the way the panel's double_option does.
func applyNullable(n client.Nullable[string], dst **string) {
	if n.IsZero() {
		return
	}
	if v, ok := n.Get(); ok {
		*dst = &v
	} else {
		*dst = nil
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"errors": []string{msg}})
}

// --- locations ---

func locationName(l *client.Location) string       { return l.Name }
func locationCreated(l *client.Location) time.Time { return l.Created }

// addLocation creates a location directly, as if someone made it in the panel UI.
func (f *fakePanel) addLocation(name string) {
	f.lock(func() { f.insertLocation(client.CreateLocationRequest{Name: name}) })
}

// locationByName returns a copy of the stored location, or nil.
func (f *fakePanel) locationByName(name string) *client.Location {
	var out *client.Location
	f.lock(func() {
		if l := findByName(f.locations, name, locationName); l != nil {
			c := *l
			out = &c
		}
	})
	return out
}

func (f *fakePanel) deleteLocationByName(name string) {
	f.lock(func() {
		if l := findByName(f.locations, name, locationName); l != nil {
			delete(f.locations, l.UUID)
		}
	})
}

func (f *fakePanel) insertLocation(req client.CreateLocationRequest) *client.Location {
	id, created := f.newUUID()
	l := &client.Location{UUID: id, Name: req.Name, Description: req.Description, Flag: req.Flag, Created: created}
	if req.BackupConfigurationUUID != nil {
		l.BackupConfiguration = &client.BackupConfiguration{UUID: *req.BackupConfigurationUUID, Name: "backup"}
	}
	f.locations[id] = l
	return l
}

func (f *fakePanel) listLocations(w http.ResponseWriter, r *http.Request) {
	writePage(w, r, "locations", f.locations, locationName, locationCreated, func(l *client.Location) any { return l })
}

func (f *fakePanel) createLocation(w http.ResponseWriter, r *http.Request) {
	var req client.CreateLocationRequest
	if !decode(w, r, &req) {
		return
	}
	if nameTaken(f.locations, req.Name, "", locationName) {
		writeError(w, http.StatusConflict, "location with name already exists")
		return
	}
	writeJSON(w, map[string]any{"location": f.insertLocation(req)})
}

func (f *fakePanel) getLocation(w http.ResponseWriter, r *http.Request) {
	if l, ok := lookup(w, r, f.locations, "location"); ok {
		writeJSON(w, map[string]any{"location": l})
	}
}

func (f *fakePanel) patchLocation(w http.ResponseWriter, r *http.Request) {
	l, ok := lookup(w, r, f.locations, "location")
	var req client.UpdateLocationRequest
	if !ok || !decode(w, r, &req) {
		return
	}
	if name, ok := req.Name.Get(); ok {
		if nameTaken(f.locations, name, l.UUID, locationName) {
			writeError(w, http.StatusConflict, "location with name already exists")
			return
		}
		l.Name = name
	}
	applyNullable(req.Description, &l.Description)
	applyNullable(req.Flag, &l.Flag)
	if !req.BackupConfigurationUUID.IsZero() {
		if v, ok := req.BackupConfigurationUUID.Get(); ok {
			l.BackupConfiguration = &client.BackupConfiguration{UUID: v, Name: "backup"}
		} else {
			l.BackupConfiguration = nil
		}
	}
	writeJSON(w, map[string]any{})
}

func (f *fakePanel) deleteLocation(w http.ResponseWriter, r *http.Request) {
	if l, ok := lookup(w, r, f.locations, "location"); ok {
		if f.locationHasNodes(l.UUID) {
			writeError(w, http.StatusConflict, "location has nodes, cannot delete")
			return
		}
		delete(f.locations, l.UUID)
		writeJSON(w, map[string]any{})
	}
}

// --- roles ---

func roleName(r *client.Role) string       { return r.Name }
func roleCreated(r *client.Role) time.Time { return r.Created }

func (f *fakePanel) roleByName(name string) *client.Role {
	var out *client.Role
	f.lock(func() {
		if r := findByName(f.roles, name, roleName); r != nil {
			c := *r
			out = &c
		}
	})
	return out
}

func (f *fakePanel) listRoles(w http.ResponseWriter, r *http.Request) {
	writePage(w, r, "roles", f.roles, roleName, roleCreated, func(r *client.Role) any { return r })
}

func (f *fakePanel) createRole(w http.ResponseWriter, r *http.Request) {
	var req client.CreateRoleRequest
	if !decode(w, r, &req) {
		return
	}
	if req.AdminPermissions == nil || req.ServerPermissions == nil {
		writeError(w, http.StatusBadRequest, "admin_permissions and server_permissions are required")
		return
	}
	if nameTaken(f.roles, req.Name, "", roleName) {
		writeError(w, http.StatusConflict, "role with name already exists")
		return
	}
	id, created := f.newUUID()
	role := &client.Role{
		UUID: id, Name: req.Name, Description: req.Description, RequireTwoFactor: req.RequireTwoFactor,
		AdminPermissions: req.AdminPermissions, ServerPermissions: req.ServerPermissions, Created: created,
	}
	f.roles[id] = role
	writeJSON(w, map[string]any{"role": role})
}

func (f *fakePanel) getRole(w http.ResponseWriter, r *http.Request) {
	if role, ok := lookup(w, r, f.roles, "role"); ok {
		writeJSON(w, map[string]any{"role": role})
	}
}

func (f *fakePanel) patchRole(w http.ResponseWriter, r *http.Request) {
	role, ok := lookup(w, r, f.roles, "role")
	var req client.UpdateRoleRequest
	if !ok || !decode(w, r, &req) {
		return
	}
	if req.Name != nil {
		if nameTaken(f.roles, *req.Name, role.UUID, roleName) {
			writeError(w, http.StatusConflict, "role with name already exists")
			return
		}
		role.Name = *req.Name
	}
	applyNullable(req.Description, &role.Description)
	if req.RequireTwoFactor != nil {
		role.RequireTwoFactor = *req.RequireTwoFactor
	}
	// null keeps the list; [] empties it.
	if req.AdminPermissions != nil {
		role.AdminPermissions = req.AdminPermissions
	}
	if req.ServerPermissions != nil {
		role.ServerPermissions = req.ServerPermissions
	}
	writeJSON(w, map[string]any{})
}

func (f *fakePanel) deleteRole(w http.ResponseWriter, r *http.Request) {
	if role, ok := lookup(w, r, f.roles, "role"); ok {
		delete(f.roles, role.UUID)
		writeJSON(w, map[string]any{})
	}
}

// --- nests ---

func nestName(n *client.Nest) string       { return n.Name }
func nestCreated(n *client.Nest) time.Time { return n.Created }

// addEggToNest pretends an egg was imported into the nest.
func (f *fakePanel) addEggToNest(nestName string) {
	f.lock(func() {
		if n := findByName(f.nests, nestName, func(n *client.Nest) string { return n.Name }); n != nil {
			f.nestEggs[n.UUID]++
		}
	})
}

func (f *fakePanel) removeEggsFromNest(nestName string) {
	f.lock(func() {
		if n := findByName(f.nests, nestName, func(n *client.Nest) string { return n.Name }); n != nil {
			delete(f.nestEggs, n.UUID)
		}
	})
}

func (f *fakePanel) listNests(w http.ResponseWriter, r *http.Request) {
	writePage(w, r, "nests", f.nests, nestName, nestCreated, func(n *client.Nest) any { return n })
}

func (f *fakePanel) createNest(w http.ResponseWriter, r *http.Request) {
	var req client.CreateNestRequest
	if !decode(w, r, &req) {
		return
	}
	if nameTaken(f.nests, req.Name, "", nestName) {
		writeError(w, http.StatusConflict, "nest with name already exists")
		return
	}
	id, created := f.newUUID()
	n := &client.Nest{UUID: id, Name: req.Name, Author: req.Author, Description: req.Description, Created: created}
	f.nests[id] = n
	writeJSON(w, map[string]any{"nest": n})
}

func (f *fakePanel) getNest(w http.ResponseWriter, r *http.Request) {
	if n, ok := lookup(w, r, f.nests, "nest"); ok {
		writeJSON(w, map[string]any{"nest": n})
	}
}

func (f *fakePanel) patchNest(w http.ResponseWriter, r *http.Request) {
	n, ok := lookup(w, r, f.nests, "nest")
	var req client.UpdateNestRequest
	if !ok || !decode(w, r, &req) {
		return
	}
	if req.Name != nil {
		if nameTaken(f.nests, *req.Name, n.UUID, nestName) {
			writeError(w, http.StatusConflict, "nest with name already exists")
			return
		}
		n.Name = *req.Name
	}
	if req.Author != nil {
		n.Author = *req.Author
	}
	applyNullable(req.Description, &n.Description)
	writeJSON(w, map[string]any{})
}

func (f *fakePanel) deleteNest(w http.ResponseWriter, r *http.Request) {
	n, ok := lookup(w, r, f.nests, "nest")
	if !ok {
		return
	}
	// The endpoint requires a JSON body.
	var req struct {
		DeleteEggs bool `json:"delete_eggs"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.DeleteEggs {
		f.t.Errorf("provider asked the panel to delete the eggs of nest %s", n.Name)
	}
	if f.nestEggs[n.UUID] > 0 && !req.DeleteEggs {
		writeError(w, http.StatusConflict, "nest has eggs, cannot delete")
		return
	}
	delete(f.nests, n.UUID)
	writeJSON(w, map[string]any{})
}

// --- egg repositories ---

func eggRepoName(e *fakeEggRepository) string       { return e.Name }
func eggRepoCreated(e *fakeEggRepository) time.Time { return e.Created }

func (f *fakePanel) eggRepositoryByName(name string) *fakeEggRepository {
	var out *fakeEggRepository
	f.lock(func() {
		if e := findByName(f.eggRepositories, name, eggRepoName); e != nil {
			c := *e
			out = &c
		}
	})
	return out
}

// view returns the repository as the API shows it, with secrets censored.
func (e *fakeEggRepository) view() any {
	out := e.EggRepository
	out.Credentials = e.secrets
	if out.Credentials.Password != "" {
		out.Credentials.Password = censored
	}
	if out.Credentials.PrivateKey != "" {
		out.Credentials.PrivateKey = censored
	}
	if out.Credentials.Passphrase != nil {
		out.Credentials.Passphrase = new(censored)
	}
	return out
}

// normalizeSSHKey drops the comment, like the panel's parse_ssh_host_key. The panel
// keeps no host key for HTTP(S) repositories.
func normalizeSSHKey(gitURL string, k *string) *string {
	if k == nil || strings.HasPrefix(gitURL, "http") {
		return nil
	}
	f := strings.Fields(*k)
	if len(f) < 2 {
		return k
	}
	return new(f[0] + " " + f[1])
}

func origin(gitURL string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(gitURL, "https://"), "http://")
	host, _, _ := strings.Cut(s, "/")
	return host
}

func (f *fakePanel) listEggRepositories(w http.ResponseWriter, r *http.Request) {
	writePage(w, r, "egg_repositories", f.eggRepositories, eggRepoName, eggRepoCreated,
		func(e *fakeEggRepository) any { return e.view() })
}

func (f *fakePanel) createEggRepository(w http.ResponseWriter, r *http.Request) {
	var req client.CreateEggRepositoryRequest
	if !decode(w, r, &req) {
		return
	}
	for _, e := range f.eggRepositories {
		if e.Name == req.Name || e.GitRepository == req.GitRepository {
			writeError(w, http.StatusConflict, "egg repository with name or git repository already exists")
			return
		}
	}
	id, created := f.newUUID()
	e := &fakeEggRepository{
		EggRepository: client.EggRepository{
			UUID: id, Name: req.Name, Description: req.Description, GitRepository: req.GitRepository,
			SSHHostKey: normalizeSSHKey(req.GitRepository, req.SSHHostKey), AutoSync: req.AutoSync, Created: created,
		},
		secrets: client.EggRepositoryCredentials{Type: client.CredentialsNone},
	}
	if req.Credentials != nil {
		e.secrets = *req.Credentials
	}
	if req.DefaultNestUUID != nil {
		e.DefaultNest = f.nests[*req.DefaultNestUUID]
	}
	f.eggRepositories[id] = e
	writeJSON(w, map[string]any{"egg_repository": e.view()})
}

func (f *fakePanel) getEggRepository(w http.ResponseWriter, r *http.Request) {
	if e, ok := lookup(w, r, f.eggRepositories, "egg repository"); ok {
		writeJSON(w, map[string]any{"egg_repository": e.view()})
	}
}

func (f *fakePanel) patchEggRepository(w http.ResponseWriter, r *http.Request) {
	e, ok := lookup(w, r, f.eggRepositories, "egg repository")
	var req client.UpdateEggRepositoryRequest
	if !ok || !decode(w, r, &req) {
		return
	}
	if req.Name != nil {
		if nameTaken(f.eggRepositories, *req.Name, e.UUID, eggRepoName) {
			writeError(w, http.StatusConflict, "egg repository with name already exists")
			return
		}
		e.Name = *req.Name
	}
	applyNullable(req.Description, &e.Description)
	if req.GitRepository != nil {
		if origin(*req.GitRepository) != origin(e.GitRepository) {
			// The panel forgets credentials and host key when the origin changes.
			e.secrets = client.EggRepositoryCredentials{Type: client.CredentialsNone}
			e.SSHHostKey = nil
		}
		e.GitRepository = *req.GitRepository
	}
	if req.Credentials != nil { // null keeps the credentials
		e.secrets = *req.Credentials
	}
	if !req.SSHHostKey.IsZero() {
		applyNullable(req.SSHHostKey, &e.SSHHostKey)
		e.SSHHostKey = normalizeSSHKey(e.GitRepository, e.SSHHostKey)
	}
	if !req.DefaultNestUUID.IsZero() {
		e.DefaultNest = nil
		if v, ok := req.DefaultNestUUID.Get(); ok {
			e.DefaultNest = f.nests[v]
		}
	}
	if req.AutoSync != nil {
		e.AutoSync = *req.AutoSync
	}
	writeJSON(w, map[string]any{})
}

func (f *fakePanel) deleteEggRepository(w http.ResponseWriter, r *http.Request) {
	if e, ok := lookup(w, r, f.eggRepositories, "egg repository"); ok {
		delete(f.eggRepositories, e.UUID)
		writeJSON(w, map[string]any{})
	}
}

// roleFixture returns a role as if someone made it in the panel UI.
func roleFixture(id, name string) *client.Role {
	return &client.Role{UUID: id, Name: name, AdminPermissions: []string{}, ServerPermissions: []string{}}
}
