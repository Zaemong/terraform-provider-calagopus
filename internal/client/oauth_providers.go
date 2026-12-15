package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// OAuthProvider is AdminApiOAuthProvider. The panel returns client_secret in
// plain text; the provider does not keep it.
type OAuthProvider struct {
	UUID                 string            `json:"uuid"`
	Name                 string            `json:"name"`
	Description          *string           `json:"description"`
	Icon                 *string           `json:"icon"`
	ClientID             string            `json:"client_id"`
	ClientSecret         *string           `json:"client_secret"`
	AuthURL              string            `json:"auth_url"`
	TokenURL             string            `json:"token_url"`
	InfoURL              string            `json:"info_url"`
	InfoURLs             map[string]string `json:"info_urls"`
	Scopes               []string          `json:"scopes"`
	IdentifierPath       string            `json:"identifier_path"`
	EmailPath            *string           `json:"email_path"`
	UsernamePath         *string           `json:"username_path"`
	NameFirstPath        *string           `json:"name_first_path"`
	NameLastPath         *string           `json:"name_last_path"`
	AvatarURLTemplate    *string           `json:"avatar_url_template"`
	AvatarOverwrite      bool              `json:"avatar_overwrite"`
	Enabled              bool              `json:"enabled"`
	LoginViewable        bool              `json:"login_viewable"`
	LoginOnly            bool              `json:"login_only"`
	LoginBypassTwoFactor bool              `json:"login_bypass_two_factor"`
	LinkViewable         bool              `json:"link_viewable"`
	APILinkable          bool              `json:"api_linkable"`
	UserManageable       bool              `json:"user_manageable"`
	BasicAuth            bool              `json:"basic_auth"`
	PKCE                 bool              `json:"pkce"`
	Created              time.Time         `json:"created"`
}

// OAuthProviderRequest is the body of POST /api/admin/oauth-providers and,
// with ClientSecret left out, of PATCH. The provider sends every field.
type OAuthProviderRequest struct {
	Name                 string            `json:"name"`
	Description          *string           `json:"description"`
	Icon                 *string           `json:"icon"`
	Enabled              bool              `json:"enabled"`
	LoginViewable        bool              `json:"login_viewable"`
	LoginOnly            bool              `json:"login_only"`
	LoginBypassTwoFactor bool              `json:"login_bypass_two_factor"`
	LinkViewable         bool              `json:"link_viewable"`
	APILinkable          bool              `json:"api_linkable"`
	UserManageable       bool              `json:"user_manageable"`
	BasicAuth            bool              `json:"basic_auth"`
	PKCE                 bool              `json:"pkce"`
	ClientID             string            `json:"client_id"`
	ClientSecret         Nullable[string]  `json:"client_secret,omitzero"`
	AuthURL              string            `json:"auth_url"`
	TokenURL             string            `json:"token_url"`
	InfoURL              string            `json:"info_url"`
	InfoURLs             map[string]string `json:"info_urls"`
	Scopes               []string          `json:"scopes"`
	IdentifierPath       string            `json:"identifier_path"`
	EmailPath            *string           `json:"email_path"`
	UsernamePath         *string           `json:"username_path"`
	NameFirstPath        *string           `json:"name_first_path"`
	NameLastPath         *string           `json:"name_last_path"`
	AvatarURLTemplate    *string           `json:"avatar_url_template"`
	AvatarOverwrite      bool              `json:"avatar_overwrite"`
}

const oauthProvidersPath = "/api/admin/oauth-providers"

func oauthProviderPath(uuid string) string {
	return oauthProvidersPath + "/" + url.PathEscape(uuid)
}

func (c *Client) CreateOAuthProvider(ctx context.Context, req OAuthProviderRequest) (*OAuthProvider, error) {
	var out OAuthProvider
	if err := c.createResource(ctx, oauthProvidersPath, "oauth_provider", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetOAuthProvider(ctx context.Context, uuid string) (*OAuthProvider, error) {
	var out OAuthProvider
	if err := c.getResource(ctx, oauthProviderPath(uuid), "oauth_provider", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateOAuthProvider(ctx context.Context, uuid string, req OAuthProviderRequest) error {
	return c.do(ctx, http.MethodPatch, oauthProviderPath(uuid), nil, req, nil)
}

func (c *Client) DeleteOAuthProvider(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, oauthProviderPath(uuid), nil, nil, nil)
}

func (c *Client) ListOAuthProviders(ctx context.Context, page, perPage int, search string) (*Page[OAuthProvider], error) {
	return listResource[OAuthProvider](ctx, c, oauthProvidersPath, "oauth_providers", page, perPage, search)
}

func (c *Client) FindOAuthProviderByName(ctx context.Context, name string) (*OAuthProvider, error) {
	return findByName(ctx, name, c.ListOAuthProviders, func(p OAuthProvider) string { return p.Name })
}

// OAuthMapping is AdminApiOAuthProviderMapping. Matcher and mapping are tagged
// unions; the provider keeps them as JSON.
type OAuthMapping struct {
	UUID    string          `json:"uuid"`
	Name    *string         `json:"name"`
	Matcher json.RawMessage `json:"matcher"`
	Mapping json.RawMessage `json:"mapping"`
	Created time.Time       `json:"created"`
}

// OAuthMappingRequest is the body of POST and PATCH
// /api/admin/oauth-providers/{provider}/mappings.
type OAuthMappingRequest struct {
	Name    *string         `json:"name"`
	Matcher json.RawMessage `json:"matcher"`
	Mapping json.RawMessage `json:"mapping"`
}

func oauthMappingsPath(provider string) string {
	return oauthProviderPath(provider) + "/mappings"
}

func oauthMappingPath(provider, mapping string) string {
	return oauthMappingsPath(provider) + "/" + url.PathEscape(mapping)
}

func (c *Client) CreateOAuthMapping(ctx context.Context, provider string, req OAuthMappingRequest) (*OAuthMapping, error) {
	var out OAuthMapping
	if err := c.createResource(ctx, oauthMappingsPath(provider), "oauth_mapping", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetOAuthMapping(ctx context.Context, provider, mapping string) (*OAuthMapping, error) {
	var out OAuthMapping
	if err := c.getResource(ctx, oauthMappingPath(provider, mapping), "oauth_mapping", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateOAuthMapping sends every field; a null name clears it.
func (c *Client) UpdateOAuthMapping(ctx context.Context, provider, mapping string, req OAuthMappingRequest) error {
	return c.do(ctx, http.MethodPatch, oauthMappingPath(provider, mapping), nil, req, nil)
}

func (c *Client) DeleteOAuthMapping(ctx context.Context, provider, mapping string) error {
	return c.do(ctx, http.MethodDelete, oauthMappingPath(provider, mapping), nil, nil, nil)
}

// ListOAuthMappings returns every mapping of the provider.
func (c *Client) ListOAuthMappings(ctx context.Context, provider string) ([]OAuthMapping, error) {
	var all []OAuthMapping
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("per_page", strconv.Itoa(MaxPerPage))
		var out Page[OAuthMapping]
		if err := c.doEnveloped(ctx, http.MethodGet, oauthMappingsPath(provider), q, nil, "oauth_mappings", &out); err != nil {
			return nil, err
		}
		all = append(all, out.Data...)
		if len(out.Data) == 0 || int64(len(all)) >= out.Total {
			return all, nil
		}
	}
}
