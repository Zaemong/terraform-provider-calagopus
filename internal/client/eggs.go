package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Egg is the part of AdminApiNestEgg the provider reads.
type Egg struct {
	UUID                 string            `json:"uuid"`
	EggRepositoryEgg     *EggRepositoryRef `json:"egg_repository_egg"`
	EggRepositoryEggHash *string           `json:"egg_repository_egg_hash"`
	Name                 string            `json:"name"`
	Description          *string           `json:"description"`
	Author               string            `json:"author"`
	StartupCommands      map[string]string `json:"startup_commands"`
	DockerImages         map[string]string `json:"docker_images"`
	Created              time.Time         `json:"created"`
}

// EggRepositoryRef is the repository egg an egg was installed from.
type EggRepositoryRef struct {
	UUID          string `json:"uuid"`
	Path          string `json:"path"`
	Hash          string `json:"hash"`
	EggRepository struct {
		UUID string `json:"uuid"`
		Name string `json:"name"`
	} `json:"egg_repository"`
}

// ExportedEggVariable is a variable in the panel's exported egg format.
type ExportedEggVariable struct {
	Name         string   `json:"name"`
	Description  *string  `json:"description"`
	EnvVariable  string   `json:"env_variable"`
	DefaultValue *string  `json:"default_value"`
	UserViewable bool     `json:"user_viewable"`
	UserEditable bool     `json:"user_editable"`
	Secret       bool     `json:"secret"`
	Rules        []string `json:"rules"`
}

// RepositoryEgg is AdminApiEggRepositoryEgg: an egg file found in a repository.
type RepositoryEgg struct {
	UUID string `json:"uuid"`
	Path string `json:"path"`
	Hash string `json:"hash"`
}

func eggsPath(nest string) string {
	return nestPath(nest) + "/eggs"
}

func eggPath(nest, egg string) string {
	return eggsPath(nest) + "/" + url.PathEscape(egg)
}

// ImportEgg creates an egg from an egg in the panel's export format, which also
// accepts Pterodactyl eggs. The panel answers 409 when the name is taken in the nest.
func (c *Client) ImportEgg(ctx context.Context, nest string, egg json.RawMessage) (*Egg, error) {
	var out Egg
	if err := c.createResource(ctx, eggsPath(nest)+"/import", "egg", egg, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetEgg returns an egg of a nest.
func (c *Client) GetEgg(ctx context.Context, nest, egg string) (*Egg, error) {
	var out Egg
	if err := c.getResource(ctx, eggPath(nest, egg), "egg", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ExportEgg returns the egg in the panel's export format, variables included.
func (c *Client) ExportEgg(ctx context.Context, nest, egg string) (json.RawMessage, error) {
	var out json.RawMessage
	if err := c.do(ctx, http.MethodGet, eggPath(nest, egg)+"/export", nil, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateEggFromJSON replaces the egg with an egg in the export format. Variables
// in the file are added or updated; the others are kept.
func (c *Client) UpdateEggFromJSON(ctx context.Context, nest, egg string, exported json.RawMessage) error {
	return c.do(ctx, http.MethodPost, eggPath(nest, egg)+"/update/import", nil, exported, nil)
}

// UpdateEggFromRepository replaces the egg with the current version of the
// repository egg it is linked to.
func (c *Client) UpdateEggFromRepository(ctx context.Context, nest, egg string) error {
	return c.do(ctx, http.MethodPost, eggPath(nest, egg)+"/update/repository", nil, nil, nil)
}

// LinkEgg links the egg to a repository egg, or unlinks it when repositoryEgg is nil.
func (c *Client) LinkEgg(ctx context.Context, nest, egg string, repositoryEgg *string) error {
	body := struct {
		EggRepositoryEggUUID Nullable[string] `json:"egg_repository_egg_uuid"`
	}{FromPtr(repositoryEgg)}
	return c.do(ctx, http.MethodPatch, eggPath(nest, egg), nil, body, nil)
}

// MoveEgg moves the egg to another nest.
func (c *Client) MoveEgg(ctx context.Context, nest, egg, destination string) error {
	body := struct {
		DestinationNestUUID string `json:"destination_nest_uuid"`
	}{destination}
	return c.do(ctx, http.MethodPost, eggPath(nest, egg)+"/move", nil, body, nil)
}

// DeleteEgg deletes an egg. The panel refuses with 409 while servers use it.
func (c *Client) DeleteEgg(ctx context.Context, nest, egg string) error {
	return c.do(ctx, http.MethodDelete, eggPath(nest, egg), nil, nil, nil)
}

// FindEggByName returns the egg in the nest whose name is exactly name.
func (c *Client) FindEggByName(ctx context.Context, nest, name string) (*Egg, error) {
	list := func(ctx context.Context, page, perPage int, search string) (*Page[Egg], error) {
		return listResource[Egg](ctx, c, eggsPath(nest), "eggs", page, perPage, search)
	}
	return findByName(ctx, name, list, func(e Egg) string { return e.Name })
}

func repositoryEggsPath(repository string) string {
	return eggRepositoryPath(repository) + "/eggs"
}

// FindRepositoryEgg returns the egg at path in the repository. The panel lists
// paths with a leading "./"; path may leave it out.
func (c *Client) FindRepositoryEgg(ctx context.Context, repository, path string) (*RepositoryEgg, error) {
	list := func(ctx context.Context, page, perPage int, search string) (*Page[RepositoryEgg], error) {
		return listResource[RepositoryEgg](ctx, c, repositoryEggsPath(repository), "egg_repository_eggs", page, perPage, search)
	}
	return findByName(ctx, RepositoryEggPath(path), list, func(e RepositoryEgg) string { return RepositoryEggPath(e.Path) })
}

// RepositoryEggPath returns path without a leading "./", to compare paths.
func RepositoryEggPath(path string) string {
	return strings.TrimPrefix(path, "./")
}

// SyncEggRepository pulls the repository and returns how many eggs it found.
func (c *Client) SyncEggRepository(ctx context.Context, repository string) (int64, error) {
	var out struct {
		Found int64 `json:"found"`
	}
	if err := c.do(ctx, http.MethodPost, eggRepositoryPath(repository)+"/sync", nil, nil, &out); err != nil {
		return 0, err
	}
	return out.Found, nil
}

// InstallRepositoryEgg creates an egg in the nest from a repository egg. created
// is false when the nest already had an egg with that name, which the panel
// returns instead.
func (c *Client) InstallRepositoryEgg(ctx context.Context, repository, repositoryEgg, nest string) (egg *Egg, created bool, err error) {
	body := struct {
		NestUUID string `json:"nest_uuid"`
	}{nest}
	var out struct {
		Egg     Egg  `json:"egg"`
		Created bool `json:"created"`
	}
	path := repositoryEggsPath(repository) + "/" + url.PathEscape(repositoryEgg) + "/install"
	if err := c.do(ctx, http.MethodPost, path, nil, body, &out); err != nil {
		return nil, false, err
	}
	return &out.Egg, out.Created, nil
}
