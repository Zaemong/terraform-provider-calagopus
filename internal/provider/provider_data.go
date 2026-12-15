package provider

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

// providerData is what Configure passes to resources and data sources.
type providerData struct {
	api   *client.Client // nil when api_key is not set
	login *loginConfig   // nil when username is not set
}

type loginConfig struct {
	url       string
	userAgent string
	opts      client.LoginOptions
}

// sessions keeps one logged-in session per panel URL and user for the life of
// the provider process. Every login creates a session in the panel, and the
// panel limits logins (20 per 5 minutes by default) and accepts each TOTP step
// once, so resources share the session instead of logging in for every call.
var sessions = struct {
	sync.Mutex
	m map[string]*client.Client
}{m: map[string]*client.Client{}}

func (l *loginConfig) key() string { return l.url + "\x00" + l.opts.Username }

func (d *providerData) apiClient() (*client.Client, error) {
	if d == nil {
		return nil, errors.New("the provider is not configured")
	}
	if d.api == nil {
		return nil, errors.New("this resource needs an API key: set api_key in the provider block " +
			"or the " + envAPIKey + " environment variable")
	}
	return d.api, nil
}

func (d *providerData) sessionClient(ctx context.Context) (*client.Client, error) {
	if d == nil {
		return nil, errors.New("the provider is not configured")
	}
	if d.login == nil {
		return nil, fmt.Errorf("this change needs an administrator signed in with a session, because the panel "+
			"does not allow it with an API key: set username and password in the provider block or the %s and %s "+
			"environment variables", envUsername, envPassword)
	}
	sessions.Lock()
	defer sessions.Unlock()
	if c, ok := sessions.m[d.login.key()]; ok {
		return c, nil
	}
	c, err := client.Login(ctx, d.login.url, d.login.opts, client.WithUserAgent(d.login.userAgent))
	if err != nil {
		return nil, err
	}
	sessions.m[d.login.key()] = c
	return c, nil
}

// withSession calls fn with the session client. If the panel answers 401, as for
// an expired session, it logs in again and calls fn once more.
func (d *providerData) withSession(ctx context.Context, fn func(*client.Client) error) error {
	c, err := d.sessionClient(ctx)
	if err != nil {
		return err
	}
	err = fn(c)
	if !client.IsUnauthorized(err) {
		return err
	}
	d.dropSession(c)
	if c, err = d.sessionClient(ctx); err != nil {
		return err
	}
	return fn(c)
}

// dropSession forgets c, such as after the panel answered 401 for it.
func (d *providerData) dropSession(c *client.Client) {
	sessions.Lock()
	defer sessions.Unlock()
	if sessions.m[d.login.key()] == c {
		delete(sessions.m, d.login.key())
	}
}

// providerDataFrom casts the value Configure stored in ProviderData. It returns
// nil without an error while the provider is not configured yet.
func providerDataFrom(data any) (*providerData, diag.Diagnostics) {
	var diags diag.Diagnostics
	if data == nil {
		return nil, diags
	}
	d, ok := data.(*providerData)
	if !ok {
		diags.AddError("Unexpected provider data",
			fmt.Sprintf("Expected *providerData, got %T. This is a bug in the provider.", data))
		return nil, diags
	}
	return d, diags
}

// clientFromProviderData returns the API key client for the resources that use
// one. It returns nil without an error while the provider is not configured yet.
func clientFromProviderData(data any) (*client.Client, diag.Diagnostics) {
	d, diags := providerDataFrom(data)
	if d == nil || diags.HasError() {
		return nil, diags
	}
	c, err := d.apiClient()
	if err != nil {
		diags.AddError("Missing API key", err.Error())
		return nil, diags
	}
	return c, diags
}
