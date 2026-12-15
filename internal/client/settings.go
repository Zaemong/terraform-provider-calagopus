package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// Settings is the panel's settings object as generic JSON. Numbers are json.Number.
//
// The settings have about a hundred fields in a dozen groups, and the provider
// only sends the fields that are configured. A generic map keeps the client
// small; the provider describes the fields it manages in its own tables.
type Settings map[string]any

const settingsPath = "/api/admin/settings"

// GetSettings returns the current settings. It needs the settings.read admin
// permission. The panel returns secrets such as the captcha secret key in plain
// text.
func (c *Client) GetSettings(ctx context.Context) (Settings, error) {
	_, body, err := c.send(ctx, http.MethodGet, settingsPath, nil, nil)
	if err != nil {
		return nil, err
	}
	var env struct {
		Settings json.RawMessage `json:"settings"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("GET %s: decode response: %w", settingsPath, err)
	}
	if env.Settings == nil {
		return nil, fmt.Errorf("GET %s: response has no \"settings\" field", settingsPath)
	}
	dec := json.NewDecoder(bytes.NewReader(env.Settings))
	dec.UseNumber()
	var s Settings
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("GET %s: decode settings: %w", settingsPath, err)
	}
	return s, nil
}

// UpdateSettings sends a partial settings object. Fields that are left out keep
// their value; a null clears the fields that can be empty. Groups such as "app"
// are merged field by field, while storage_driver, mail_mode and captcha_provider
// are replaced as a whole. It needs the settings.update admin permission.
//
// Mail delivery, storage, panel URLs, two-factor, password login and the WebAuthn
// relying party can only be changed with a session of an administrator (see
// Login). With an API key, the panel answers 403.
func (c *Client) UpdateSettings(ctx context.Context, s Settings) error {
	return c.do(ctx, http.MethodPut, settingsPath, nil, s, nil)
}

// Group returns the object at key, or nil if it is missing or not an object.
func (s Settings) Group(key string) map[string]any {
	g, _ := s[key].(map[string]any)
	return g
}
