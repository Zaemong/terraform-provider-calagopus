package client

import (
	"context"
	"encoding/base32"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// RFC 6238 appendix B, SHA-1 vectors, cut to 6 digits.
func TestTOTPCodeRFC6238(t *testing.T) {
	secret := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	tests := []struct {
		unix int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	for _, tt := range tests {
		got, err := TOTPCode(secret, time.Unix(tt.unix, 0))
		if err != nil {
			t.Fatal(err)
		}
		if got != tt.want {
			t.Errorf("TOTPCode at %d = %s, want %s", tt.unix, got, tt.want)
		}
	}
}

func TestTOTPCodeAcceptsLooseSecret(t *testing.T) {
	strict := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	loose := strings.ToLower(strict[:8] + " " + strict[8:])
	a, _ := TOTPCode(strict, time.Unix(59, 0))
	b, err := TOTPCode(loose, time.Unix(59, 0))
	if err != nil || a != b {
		t.Errorf("loose secret: got %q, %v; want %q", b, err, a)
	}
	if _, err := TOTPCode("not base32!", time.Now()); err == nil {
		t.Error("invalid secret: want error")
	}
}

type fakeLogin struct {
	t          *testing.T
	secret     string
	usedStep   int64 // the last accepted TOTP step, as the panel's users.totp_last_step
	logins     int
	checks     int
	sessionKey string
	captcha    bool // answer every login with the panel's captcha error
}

func (f *fakeLogin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch r.URL.Path {
	case "/api/auth/login":
		f.logins++
		if f.captcha {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"errors":["captcha: required"]}`)
			return
		}
		if body["user"] != "tf" || body["password"] != "pw" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"errors":["invalid username or password"]}`)
			return
		}
		if f.secret == "" {
			http.SetCookie(w, &http.Cookie{Name: "calagopus_session", Value: f.sessionKey, Secure: true})
			_, _ = io.WriteString(w, `{"type":"completed","user":{}}`)
			return
		}
		_, _ = io.WriteString(w, `{"type":"two_factor_required","user":{},"token":"jwt","methods":["totp"]}`)
	case "/api/auth/login/checkpoint":
		f.checks++
		if body["confirmation_token"] != "jwt" || body["method"] != "totp" {
			f.t.Errorf("checkpoint body = %v", body)
		}
		// Accept the code of the current step only; the tests control the clock.
		step := int64(-1)
		for s := int64(0); s < 10; s++ {
			if c, _ := TOTPCode(f.secret, time.Unix(s*30, 0)); c == body["code"] {
				step = s
			}
		}
		if step < 0 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"errors":["invalid confirmation code"]}`)
			return
		}
		if step <= f.usedStep {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"errors":["this code has already been used"]}`)
			return
		}
		f.usedStep = step
		http.SetCookie(w, &http.Cookie{Name: "calagopus_session", Value: f.sessionKey})
		_, _ = io.WriteString(w, `{"user":{}}`)
	case "/api/admin/settings":
		if got := r.Header.Get("Cookie"); got != "calagopus_session="+f.sessionKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "" {
			f.t.Error("session client sent an Authorization header")
		}
		_, _ = io.WriteString(w, `{"settings":{"app":{"name":"Calagopus","session_duration_seconds":604800}}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestLoginWithoutTwoFactor(t *testing.T) {
	f := &fakeLogin{t: t, sessionKey: "abc"}
	srv := httptest.NewServer(f)
	defer srv.Close()

	c, err := Login(context.Background(), srv.URL, LoginOptions{Username: "tf", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	// The cookie is marked Secure but the panel is on http: it must still be sent.
	s, err := c.GetSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Group("app")["session_duration_seconds"]; got != json.Number("604800") {
		t.Errorf("session_duration_seconds = %#v, want json.Number", got)
	}
}

func TestLoginWrongPassword(t *testing.T) {
	f := &fakeLogin{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()

	_, err := Login(context.Background(), srv.URL, LoginOptions{Username: "tf", Password: "nope"})
	if err == nil || !strings.Contains(err.Error(), "invalid username or password") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginCaptchaRequired(t *testing.T) {
	f := &fakeLogin{t: t, captcha: true}
	srv := httptest.NewServer(f)
	defer srv.Close()

	_, err := Login(context.Background(), srv.URL, LoginOptions{Username: "tf", Password: "pw"})
	if err == nil || !strings.Contains(err.Error(), "captcha enabled") || !strings.Contains(err.Error(), "captcha: required") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginTwoFactorNeedsSecret(t *testing.T) {
	f := &fakeLogin{t: t, secret: "JBSWY3DPEHPK3PXP", usedStep: -1}
	srv := httptest.NewServer(f)
	defer srv.Close()

	_, err := Login(context.Background(), srv.URL, LoginOptions{Username: "tf", Password: "pw"})
	if err == nil || !strings.Contains(err.Error(), "no TOTP secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginRetriesUsedCode(t *testing.T) {
	f := &fakeLogin{t: t, secret: "JBSWY3DPEHPK3PXP", usedStep: 2, sessionKey: "xyz"}
	srv := httptest.NewServer(f)
	defer srv.Close()

	now := time.Unix(2*30+10, 0) // step 2, which an earlier login already used
	var slept time.Duration
	o := LoginOptions{
		Username: "tf", Password: "pw", TOTPSecret: f.secret,
		now: func() time.Time { return now },
		sleep: func(_ context.Context, d time.Duration) error {
			slept += d
			now = now.Add(d)
			return nil
		},
	}
	c, err := Login(context.Background(), srv.URL, o)
	if err != nil {
		t.Fatal(err)
	}
	if f.checks != 2 {
		t.Errorf("checkpoint calls = %d, want 2", f.checks)
	}
	if slept != 21*time.Second {
		t.Errorf("slept %s, want 21s (to the next step plus a second)", slept)
	}
	if _, err := c.GetSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
}
