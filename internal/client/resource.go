package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// The panel wraps every admin resource in an object named after it, such as
// {"location": {...}} or {"locations": {"total": 1, "data": [...]}}. These helpers
// unwrap that envelope, so each resource file only lists its paths and types.

func (c *Client) createResource(ctx context.Context, path, key string, body any, out any) error {
	return c.doEnveloped(ctx, http.MethodPost, path, nil, body, key, out)
}

func (c *Client) getResource(ctx context.Context, path, key string, out any) error {
	return c.doEnveloped(ctx, http.MethodGet, path, nil, nil, key, out)
}

func (c *Client) doEnveloped(ctx context.Context, method, path string, query url.Values, body any, key string, out any) error {
	var env map[string]json.RawMessage
	if err := c.do(ctx, method, path, query, body, &env); err != nil {
		return err
	}
	raw, ok := env[key]
	if !ok {
		return fmt.Errorf("%s %s: response has no %q field", method, path, key)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s %s: decode %q: %w", method, path, key, err)
	}
	return nil
}

func listResource[T any](ctx context.Context, c *Client, path, key string, page, perPage int, search string) (*Page[T], error) {
	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	q.Set("per_page", strconv.Itoa(perPage))
	if search != "" {
		q.Set("search", search)
	}
	var out Page[T]
	if err := c.doEnveloped(ctx, http.MethodGet, path, q, nil, key, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
