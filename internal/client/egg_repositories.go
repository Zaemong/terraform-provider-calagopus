package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Credential types of EggRepositoryCredentials.
const (
	CredentialsNone       = "none"
	CredentialsPassword   = "password"
	CredentialsPrivateKey = "private_key"
)

// EggRepositoryCredentials is the tagged union EggRepositoryCredentials.
//
// The panel never returns secrets: in responses, password, private_key and
// passphrase hold a placeholder.
type EggRepositoryCredentials struct {
	Type       string  `json:"type"`
	Username   string  `json:"username,omitempty"`
	Password   string  `json:"password,omitempty"`
	PrivateKey string  `json:"private_key,omitempty"`
	Passphrase *string `json:"passphrase,omitempty"`
}

// EggRepository is AdminApiEggRepository.
type EggRepository struct {
	UUID          string                   `json:"uuid"`
	Name          string                   `json:"name"`
	Description   *string                  `json:"description"`
	GitRepository string                   `json:"git_repository"`
	Credentials   EggRepositoryCredentials `json:"credentials"`
	SSHHostKey    *string                  `json:"ssh_host_key"`
	DefaultNest   *Nest                    `json:"default_nest"`
	AutoSync      bool                     `json:"auto_sync"`
	LastSynced    *time.Time               `json:"last_synced"`
	Created       time.Time                `json:"created"`
}

// DefaultNestUUID returns the UUID of the repository's default nest, or nil.
func (r *EggRepository) DefaultNestUUID() *string {
	if r.DefaultNest == nil {
		return nil
	}
	return &r.DefaultNest.UUID
}

// CreateEggRepositoryRequest is the body of POST /api/admin/egg-repositories.
// After creating the repository, the panel syncs it in the background and only
// logs a failed sync.
type CreateEggRepositoryRequest struct {
	Name            string                    `json:"name"`
	Description     *string                   `json:"description,omitempty"`
	GitRepository   string                    `json:"git_repository"`
	Credentials     *EggRepositoryCredentials `json:"credentials,omitempty"`
	SSHHostKey      *string                   `json:"ssh_host_key,omitempty"`
	DefaultNestUUID *string                   `json:"default_nest_uuid,omitempty"`
	AutoSync        bool                      `json:"auto_sync"`
}

// UpdateEggRepositoryRequest is the body of PATCH /api/admin/egg-repositories/{egg_repository}.
//
// Credentials cannot be cleared with null: send Type "none" instead. When
// git_repository moves to another scheme, host or port, the panel resets the
// credentials and the SSH host key unless the request sets them.
type UpdateEggRepositoryRequest struct {
	Name            *string                   `json:"name,omitempty"`
	Description     Nullable[string]          `json:"description,omitzero"`
	GitRepository   *string                   `json:"git_repository,omitempty"`
	Credentials     *EggRepositoryCredentials `json:"credentials,omitempty"`
	SSHHostKey      Nullable[string]          `json:"ssh_host_key,omitzero"`
	DefaultNestUUID Nullable[string]          `json:"default_nest_uuid,omitzero"`
	AutoSync        *bool                     `json:"auto_sync,omitempty"`
}

const eggRepositoriesPath = "/api/admin/egg-repositories"

func eggRepositoryPath(uuid string) string {
	return eggRepositoriesPath + "/" + url.PathEscape(uuid)
}

// CreateEggRepository creates an egg repository and returns it.
func (c *Client) CreateEggRepository(ctx context.Context, req CreateEggRepositoryRequest) (*EggRepository, error) {
	var out EggRepository
	if err := c.createResource(ctx, eggRepositoriesPath, "egg_repository", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetEggRepository returns the egg repository with the given UUID.
func (c *Client) GetEggRepository(ctx context.Context, uuid string) (*EggRepository, error) {
	var out EggRepository
	if err := c.getResource(ctx, eggRepositoryPath(uuid), "egg_repository", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateEggRepository changes the fields set in req.
func (c *Client) UpdateEggRepository(ctx context.Context, uuid string, req UpdateEggRepositoryRequest) error {
	return c.do(ctx, http.MethodPatch, eggRepositoryPath(uuid), nil, req, nil)
}

// DeleteEggRepository deletes an egg repository.
func (c *Client) DeleteEggRepository(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, eggRepositoryPath(uuid), nil, nil, nil)
}

// ListEggRepositories returns one page of egg repositories.
func (c *Client) ListEggRepositories(ctx context.Context, page, perPage int, search string) (*Page[EggRepository], error) {
	return listResource[EggRepository](ctx, c, eggRepositoriesPath, "egg_repositories", page, perPage, search)
}

// FindEggRepositoryByName returns the egg repository whose name is exactly name.
func (c *Client) FindEggRepositoryByName(ctx context.Context, name string) (*EggRepository, error) {
	return findByName(ctx, name, c.ListEggRepositories, func(r EggRepository) string { return r.Name })
}
