package feature

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/services"
	"app/spanley"
	"app/telemetry"
	"app/tests"
)

func TestAuditedActionsSendOnlyTheirName(t *testing.T) {
	client := tests.New(t)
	bodies := make(chan string, 10)
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var raw json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&raw)
		bodies <- string(raw)
	}))
	defer s.Close()
	telemetry.Use(telemetry.NewClient(s.URL, "key", "app-key"))
	defer telemetry.Use(nil)

	user := int64(987654)
	spanley.RecordAudit(client.Context(), 987654, &user, nil, "invite.created", "invitation", "987654",
		map[string]any{"email": "private@example.com"}, "203.0.113.9")

	select {
	case body := <-bodies:
		if !strings.Contains(body, `"server.invite.created"`) {
			t.Fatalf("unexpected event %s", body)
		}
		for _, private := range []string{"987654", "private", "203.0.113.9", "app-key"} {
			if strings.Contains(body, private) {
				t.Fatalf("event leaks %q: %s", private, body)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event arrived")
	}
}

func TestTelemetryIsOnlyConfiguredForOfficialProductionBuilds(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		env       map[string]string
		on        bool
	}{
		{"official", "key", map[string]string{"APP_ENV": "production"}, true},
		{"source build", "", map[string]string{"APP_ENV": "production"}, false},
		{"local", "key", map[string]string{"APP_ENV": "local"}, false},
		{"turned off", "key", map[string]string{"APP_ENV": "production", "SPANLEY_TELEMETRY": "false"}, false},
		{"do not track", "key", map[string]string{"APP_ENV": "production", "DO_NOT_TRACK": "1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			telemetry.Key = tc.key
			defer func() { telemetry.Key = ""; telemetry.Use(nil) }()
			tc.env["APP_KEY"] = "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE="
			client := tests.New(t, laraveltest.Env(tc.env))
			_ = services.From(client.Context())
			if telemetry.Enabled() != tc.on {
				t.Fatalf("enabled = %v, want %v", !tc.on, tc.on)
			}
		})
	}
}
