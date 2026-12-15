package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// LoginOptions are the credentials of a panel user for a session login.
type LoginOptions struct {
	Username string
	Password string
	// TOTPSecret is the base32 secret of the user's authenticator app. It is
	// needed when the user has two-factor authentication set up.
	TOTPSecret string

	// now and sleep are replaced in tests.
	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

// codeAlreadyUsed is the panel's error when a TOTP code from the same or a later
// step was already accepted for the user (backend/src/routes/api/auth/login/checkpoint).
const codeAlreadyUsed = "this code has already been used"

// Login signs in to the panel as a user and returns a Client that uses the
// session cookie. Some settings can only be changed by an administrator with a
// session; an API key is refused even if it belongs to an administrator.
//
// Each login creates a session in the panel. It expires after the panel's
// session duration (app.session_duration_seconds).
func Login(ctx context.Context, baseURL string, o LoginOptions, opts ...Option) (*Client, error) {
	if o.Username == "" || o.Password == "" {
		return nil, errors.New("username and password are required for a session login")
	}
	if o.now == nil {
		o.now = time.Now
	}
	if o.sleep == nil {
		o.sleep = sleepContext
	}
	c, err := newClient(baseURL, opts)
	if err != nil {
		return nil, err
	}

	resp, body, err := c.send(ctx, http.MethodPost, "/api/auth/login", nil, map[string]any{
		"user":     o.Username,
		"password": o.Password,
	})
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && slices.Contains(apiErr.Errors, "captcha: required") {
			return nil, fmt.Errorf("log in as %q: the panel has a captcha enabled, and with any captcha "+
				"provider set it requires a captcha token for every password login (shared/src/captcha.rs). "+
				"Turn the captcha off while Terraform logs in: %w", o.Username, err)
		}
		return nil, fmt.Errorf("log in as %q: %w", o.Username, err)
	}
	var login struct {
		Type    string   `json:"type"`
		Token   string   `json:"token"`
		Methods []string `json:"methods"`
	}
	if err := json.Unmarshal(body, &login); err != nil {
		return nil, fmt.Errorf("log in as %q: decode response: %w", o.Username, err)
	}

	switch login.Type {
	case "completed":
	case "two_factor_required":
		if o.TOTPSecret == "" {
			return nil, fmt.Errorf("log in as %q: the panel asks for a two-factor code (%s), but no TOTP secret is set",
				o.Username, strings.Join(login.Methods, ", "))
		}
		resp, err = c.checkpoint(ctx, o, login.Token)
		if err != nil {
			return nil, fmt.Errorf("log in as %q: %w", o.Username, err)
		}
	default:
		return nil, fmt.Errorf("log in as %q: unexpected response type %q", o.Username, login.Type)
	}

	cookie := sessionCookie(resp)
	if cookie == "" {
		return nil, fmt.Errorf("log in as %q: the panel did not set a session cookie", o.Username)
	}
	c.cookie = cookie
	return c, nil
}

// checkpoint sends the TOTP code. The panel accepts each 30-second step only once
// per user, so a code that was used moments ago (by an earlier terraform command,
// for example) is retried with the next step.
func (c *Client) checkpoint(ctx context.Context, o LoginOptions, token string) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		code, err := TOTPCode(o.TOTPSecret, o.now())
		if err != nil {
			return nil, err
		}
		resp, _, err := c.send(ctx, http.MethodPost, "/api/auth/login/checkpoint", nil, map[string]any{
			"code":               code,
			"method":             "totp",
			"confirmation_token": token,
		})
		if err == nil {
			return resp, nil
		}
		if attempt >= 2 || !hasMessage(err, codeAlreadyUsed) {
			return nil, err
		}
		if err := o.sleep(ctx, untilNextStep(o.now())); err != nil {
			return nil, err
		}
	}
}

// untilNextStep returns the time to the start of the next TOTP step, plus a
// second of margin for clock differences.
func untilNextStep(t time.Time) time.Duration {
	return t.Truncate(totpStep).Add(totpStep).Sub(t) + time.Second
}

func hasMessage(err error, msg string) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	for _, e := range apiErr.Errors {
		if e == msg {
			return true
		}
	}
	return false
}

// sessionCookie returns the cookies the login response set, as a Cookie header.
// The cookie is sent as a header rather than through a cookie jar: the panel
// marks it Secure when app.url is https, and the provider may still reach the
// panel over plain http, such as through a tunnel or on localhost.
func sessionCookie(resp *http.Response) string {
	var parts []string
	for _, ck := range resp.Cookies() {
		if ck.Value == "" {
			continue
		}
		parts = append(parts, ck.Name+"="+ck.Value)
	}
	return strings.Join(parts, "; ")
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
