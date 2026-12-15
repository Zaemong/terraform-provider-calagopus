package provider

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

// The fake's settings and login follow backend/src/routes/api/admin/settings.rs and
// backend/src/routes/api/auth/login in panel 1.2.11.

const (
	scopeHeader = "X-Fake-Scope"

	fakeUsername   = "tfadmin"
	fakePassword   = "fake-password"
	fakeTOTPSecret = "JBSWY3DPEHPK3PXP"
	fakeCookieName = "calagopus_session"
)

// fakeAuth is the one administrator of the fake panel, with TOTP set up.
type fakeAuth struct {
	lastStep int64 // users.totp_last_step
	// checkReplay rejects a code from the same or an earlier step, like the
	// panel. It is off by default: two logins within 30 seconds would make each
	// test wait for the next step. The client tests cover the retry.
	checkReplay bool
	sessions    map[string]bool // session cookie values
	next        int
	logins      int // completed logins
	// keyCannotRead makes the API key lack settings.read.
	keyCannotRead bool
}

func newFakeAuth() fakeAuth {
	return fakeAuth{lastStep: -1, sessions: map[string]bool{}}
}

func (a *fakeAuth) validSession(r *http.Request) bool {
	ck, err := r.Cookie(fakeCookieName)
	return err == nil && a.sessions[ck.Value]
}

// defaultSettings returns the settings of a new panel 1.2.11, as its GET returns them.
func defaultSettings(t *testing.T) client.Settings {
	b, err := os.ReadFile("testdata/settings-1.2.11.json")
	if err != nil {
		t.Fatal(err)
	}
	return decodeSettings(t, b)
}

func decodeSettings(t *testing.T, b []byte) client.Settings {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var s client.Settings
	if err := dec.Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *fakePanel) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if !decode(w, r, &body) {
		return
	}
	if f.settings.Group("app")["password_login_enabled"] == false {
		writeError(w, http.StatusBadRequest, "password login is disabled")
		return
	}
	if f.settings.Group("captcha_provider")["type"] != "none" {
		writeError(w, http.StatusBadRequest, "captcha is required")
		return
	}
	if body.User != fakeUsername || body.Password != fakePassword {
		writeError(w, http.StatusBadRequest, "invalid username or password")
		return
	}
	writeJSON(w, map[string]any{
		"type": "two_factor_required", "user": map[string]any{}, "token": "fake-jwt", "methods": []string{"totp"},
	})
}

func (f *fakePanel) checkpoint(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code              string `json:"code"`
		Method            string `json:"method"`
		ConfirmationToken string `json:"confirmation_token"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.ConfirmationToken != "fake-jwt" || body.Method != "totp" {
		writeError(w, http.StatusBadRequest, "invalid confirmation code")
		return
	}
	// totp-rs check_current with a skew of one step.
	now := time.Now().Unix() / 30
	matched := int64(-1)
	for step := now - 1; step <= now+1; step++ {
		if code, _ := client.TOTPCode(fakeTOTPSecret, time.Unix(step*30, 0)); code == body.Code {
			matched = step
		}
	}
	if matched < 0 {
		writeError(w, http.StatusBadRequest, "invalid confirmation code")
		return
	}
	if f.auth.checkReplay && matched <= f.auth.lastStep {
		writeError(w, http.StatusBadRequest, "this code has already been used")
		return
	}
	f.auth.lastStep = matched
	f.auth.next++
	f.auth.logins++
	key := fmt.Sprintf("session-%d", f.auth.next)
	f.auth.sessions[key] = true
	http.SetCookie(w, &http.Cookie{Name: fakeCookieName, Value: key, Path: "/", HttpOnly: true})
	writeJSON(w, map[string]any{"user": map[string]any{}})
}

// expireSessions logs everyone out, as if the sessions expired.
func (f *fakePanel) expireSessions() {
	f.lock(func() { f.auth.sessions = map[string]bool{} })
}

func (f *fakePanel) getSettings(w http.ResponseWriter, r *http.Request) {
	if f.auth.keyCannotRead && r.Header.Get(scopeHeader) == "api_key" {
		writeError(w, http.StatusForbidden, "you do not have permission to perform this action")
		return
	}
	writeJSON(w, map[string]any{"settings": f.settings})
}

// identityKeys are the settings only an administrator with a session may change
// (identity_settings).
var identityKeys = [][2]string{
	{"mail_mode", ""}, {"storage_driver", ""},
	{"app", "url"}, {"app", "additional_urls"}, {"app", "two_factor_requirement"},
	{"app", "two_factor_accepted_methods"}, {"app", "email_two_factor_enabled"},
	{"app", "password_login_enabled"}, {"webauthn", "rp_id"}, {"webauthn", "rp_origin"},
}

func identityOf(s client.Settings) string {
	parts := make([]any, 0, len(identityKeys))
	for _, k := range identityKeys {
		if k[1] == "" {
			parts = append(parts, s[k[0]])
		} else {
			parts = append(parts, s.Group(k[0])[k[1]])
		}
	}
	b, _ := json.Marshal(parts)
	return string(b)
}

// taggedKeys are replaced as a whole; the other groups are merged field by field.
var taggedKeys = []string{"storage_driver", "mail_mode", "captcha_provider"}

func (f *fakePanel) putSettings(w http.ResponseWriter, r *http.Request) {
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	var body client.Settings
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Work on a copy, so a rejected update changes nothing.
	b, _ := json.Marshal(f.settings)
	next := decodeSettings(f.t, b)
	before := identityOf(next)

	for key, v := range body {
		if slices.Contains(taggedKeys, key) {
			next[key] = v
			continue
		}
		group, ok := v.(map[string]any)
		dst := next.Group(key)
		if !ok || dst == nil {
			writeError(w, http.StatusBadRequest, "unknown settings group "+key)
			return
		}
		for field, fv := range group {
			dst[field] = fv
		}
	}
	normalizeSettings(next)

	app := next.Group("app")
	switch {
	case app["password_login_enabled"] == false:
		writeError(w, http.StatusBadRequest,
			"an enabled oauth provider is required before password login can be disabled")
		return
	case app["two_factor_requirement"] != "none" && len(app["two_factor_accepted_methods"].([]any)) == 0:
		writeError(w, http.StatusBadRequest,
			"at least one two-factor method must be accepted while two-factor is required")
		return
	case next.Group("mail_mode")["type"] == "none" &&
		(app["email_two_factor_enabled"] == true || app["email_verification_required"] == true):
		writeError(w, http.StatusBadRequest,
			"email two-factor and email verification require a mail transport to be configured")
		return
	}
	if r.Header.Get(scopeHeader) != "session" && identityOf(next) != before {
		writeError(w, http.StatusForbidden,
			"only administrators can change mail delivery, storage, panel urls, two-factor, password login or webauthn relying party settings")
		return
	}
	f.settings = next
	writeJSON(w, map[string]any{})
}

// normalizeSettings does what the panel does to some values when it saves them.
func normalizeSettings(s client.Settings) {
	app := s.Group("app")
	url := strings.TrimRight(app["url"].(string), "/")
	app["url"] = url
	extra := []any{}
	for _, u := range app["additional_urls"].([]any) {
		u := strings.TrimRight(u.(string), "/")
		if u != url && !slices.Contains(extra, any(u)) {
			extra = append(extra, u)
		}
	}
	app["additional_urls"] = extra
	app["two_factor_accepted_methods"] = dedupe(app["two_factor_accepted_methods"].([]any))

	rl := s.Group("ratelimits")
	ips := []any{}
	for _, ip := range rl["exempt_ips"].([]any) {
		ips = append(ips, withPrefix(ip.(string)))
	}
	rl["exempt_ips"] = ips
	keys := []string{}
	for _, k := range rl["exempt_api_keys"].([]any) {
		keys = append(keys, strings.ToLower(k.(string)))
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	out := make([]any, len(keys))
	for i, k := range keys {
		out[i] = k
	}
	rl["exempt_api_keys"] = out
}

func dedupe(in []any) []any {
	out := []any{}
	for _, v := range in {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// setting returns a value from the fake's settings, such as setting("app", "name").
func (f *fakePanel) setting(group, field string) any {
	var v any
	f.lock(func() { v = f.settings.Group(group)[field] })
	return v
}

func (f *fakePanel) setSetting(group, field string, v any) {
	f.lock(func() { f.settings.Group(group)[field] = v })
}
