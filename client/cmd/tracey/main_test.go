package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/tracey-hq/tracey/client/internal/config"
)

func TestIncompleteEnrollmentKeepsExistingCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer server.Close()
	p := filepath.Join(t.TempDir(), "cfg")
	if err := config.Save(p, &config.Config{ServerURL: server.URL, DeviceToken: "previous", OrgID: 1, DeviceID: 1}); err != nil {
		t.Fatal(err)
	}
	if err := cmdEnroll([]string{"--config", p, "--server", server.URL, "--token", "enroll", "--email", "test@example.invalid"}); err == nil {
		t.Error("incomplete enrollment succeeded")
	}
	cfg, err := config.Load(p)
	if err != nil || cfg.DeviceToken != "previous" {
		t.Fatal("original credentials lost")
	}
}

func TestDryRunNeverMovesCorruptState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	p := filepath.Join(home, "state.json")
	if err := os.WriteFile(p, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = cmdSync([]string{"--state", p, "--dry-run", "--agents", "codex"})
	if b, err := os.ReadFile(p); err != nil || string(b) != "{" {
		t.Error("dry run modified cursor state")
	}
}

func TestSyncAgentSelectionCannotExpandPolicy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	p := filepath.Join(home, "cfg")
	if err := config.Save(p, &config.Config{ServerURL: "https://example.invalid", DeviceToken: "test", OrgID: 1, DeviceID: 1, WatchedAgents: []string{"codex"}}); err != nil {
		t.Fatal(err)
	}
	for _, selection := range []string{"opencode", "codex,opencode", ","} {
		if err := cmdSync([]string{"--config", p, "--state", filepath.Join(home, "state"), "--agents", selection}); err == nil {
			t.Errorf("accepted disallowed selection %q", selection)
		}
	}
}
