package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNewRejectsBadInput(t *testing.T) {
	if _, err := New("gp.example.com", "k"); err == nil {
		t.Error("URL without scheme: want error")
	}
	if _, err := New("https://gp.example.com", ""); err == nil {
		t.Error("empty API key: want error")
	}
}

func TestDoSendsBearerAndParsesErrors(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q", got)
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"errors":["location not found"]}`)
	})

	_, err := c.GetLocation(context.Background(), "123e4567-e89b-12d3-a456-426614174000")
	if !IsNotFound(err) {
		t.Fatalf("IsNotFound(%v) = false", err)
	}
	if !strings.Contains(err.Error(), "location not found") {
		t.Errorf("error %q does not carry the panel's message", err)
	}
}

func TestUpdateLocationBody(t *testing.T) {
	tests := []struct {
		name string
		req  UpdateLocationRequest
		want string
	}{
		{"empty", UpdateLocationRequest{}, `{}`},
		{
			"value and null",
			UpdateLocationRequest{Name: Value("Tokyo"), Description: Null[string]()},
			`{"name":"Tokyo","description":null}`,
		},
		{
			"from pointer",
			UpdateLocationRequest{Flag: FromPtr[string](nil), BackupConfigurationUUID: FromPtr(new("b"))},
			`{"flag":null,"backup_configuration_uuid":"b"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got string
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPatch {
					t.Errorf("method = %s", r.Method)
				}
				b, _ := io.ReadAll(r.Body)
				got = string(b)
				_, _ = io.WriteString(w, `{}`)
			})
			if err := c.UpdateLocation(context.Background(), "u", tt.req); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("body = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestGetLocationUnwrapsEnvelope(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"location":{"uuid":"u1","name":"Tokyo","description":null,"flag":"jp",
			"backup_configuration":{"uuid":"b1","name":"local"},"created":"2026-12-12T00:00:00Z"}}`)
	})
	l, err := c.GetLocation(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if l.UUID != "u1" || l.Name != "Tokyo" || l.Description != nil || *l.Flag != "jp" {
		t.Errorf("unexpected location %+v", l)
	}
	if got := l.BackupConfigurationUUID(); got == nil || *got != "b1" {
		t.Errorf("BackupConfigurationUUID = %v", got)
	}
}

// fakeLocationList serves GET /api/admin/locations from names, like the panel:
// search is a case-insensitive substring match, and results are paged.
func fakeLocationList(t *testing.T, names []string, requests *int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		*requests++
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		perPage, _ := strconv.Atoi(q.Get("per_page"))
		if perPage > MaxPerPage {
			t.Errorf("per_page = %d", perPage)
		}
		search := strings.ToLower(q.Get("search"))

		var matched []Location
		for i, n := range names {
			if strings.Contains(strings.ToLower(n), search) {
				matched = append(matched, Location{UUID: fmt.Sprintf("u%d", i), Name: n})
			}
		}
		start := min((page-1)*perPage, len(matched))
		end := min(start+perPage, len(matched))
		_ = json.NewEncoder(w).Encode(map[string]Page[Location]{"locations": {
			Total: int64(len(matched)), PerPage: int64(perPage), Page: int64(page), Data: matched[start:end],
		}})
	}
}

func TestFindLocationByName(t *testing.T) {
	// 150 locations whose names contain "tokyo", so the exact match is on page 2.
	var names []string
	for i := range 150 {
		names = append(names, fmt.Sprintf("tokyo-%03d", i))
	}
	names = append(names, "Tokyo", "osaka")

	var requests int
	c := newTestClient(t, fakeLocationList(t, names, &requests))

	l, err := c.FindLocationByName(context.Background(), "Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	if l.Name != "Tokyo" || l.UUID != "u150" {
		t.Errorf("got %+v", l)
	}
	if requests != 2 {
		t.Errorf("requests = %d, want 2", requests)
	}

	_, err = c.FindLocationByName(context.Background(), "toky")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("substring only: err = %v, want ErrNotFound", err)
	}
}
