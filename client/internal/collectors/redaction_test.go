package collectors

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tracey-hq/tracey/client/internal/api"
)

func TestRedactionCoversNestedFieldsAndEscapes(t *testing.T) {
	u := Unit{Session: &api.IngestSession{
		GitRepo:  "https://user:example-password@example.invalid/project",
		Metadata: map[string]any{"nested": []string{"Bearer synthetic-key"}},
		Events: []api.IngestEvent{
			{RawPayload: json.RawMessage(`{"n":9007199254740993,"authorization":"Bear\u0065r synthetic-key"}`)},
			{RawPayload: json.RawMessage(`{"broken":"Bearer synthetic-key"`)},
		},
	}}
	redactUnit(&u)
	b, err := json.Marshal(u.Session)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "synthetic-key") || strings.Contains(string(b), "example-password") || !strings.Contains(string(b), "9007199254740993") {
		t.Fatal("redaction leaked a value or changed numeric precision")
	}
	if u.Session.GitRepo != "https://example.invalid/project" {
		t.Errorf("repository URL: %s", u.Session.GitRepo)
	}
}
