package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/karakanb/spanley/client/internal/collectors"
	"github.com/karakanb/spanley/client/internal/config"
)

func TestReviewMissingReceipt(t *testing.T) {
	home := t.TempDir()
	statePath := filepath.Join(home, "state.json")
	state, loadErr := config.LoadState(statePath)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	p := filepath.Join(home, ".claude", "projects", "repo", "example.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"type":"user","message":{"content":"Hello"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer srv.Close()
	r := New("test", "", statePath, &config.Config{ServerURL: srv.URL, WatchedAgents: []string{"claude_code"}}, state)
	_, err := r.SyncOnce(context.Background(), collectors.Options{HomeDir: home})
	persisted, loadErr := config.LoadState(statePath)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if err == nil || persisted.Count() != 0 {
		t.Errorf("err=%v, persisted offset=%d without receipt", err, persisted.Get("claude_code:"+p).ByteOffset)
	}
}

func TestReviewPauseAcrossHeartbeats(t *testing.T) {
	home := t.TempDir()
	statePath := filepath.Join(home, "state.json")
	state, loadErr := config.LoadState(statePath)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	hb := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/devices/heartbeat" {
			w.Write([]byte(`{"ok":true}`))
			return
		}
		hb++
		if hb == 1 {
			w.Write([]byte(`{"ok":true,"device_id":1,"remote_config":{"allow_remote_commands":true,"paused":false},"pending_commands":[{"id":1,"command_type":"pause"}]}`))
			return
		}
		w.Write([]byte(`{"ok":true,"device_id":1,"remote_config":{"allow_remote_commands":true,"paused":false}}`))
	}))
	defer srv.Close()
	cfg := &config.Config{ServerURL: srv.URL, DeviceID: 1, DeviceToken: "test", OrgID: 1, WatchedAgents: []string{"claude_code"}}
	cfgPath := filepath.Join(home, "cfg")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	r := New("test", cfgPath, statePath, cfg, state)
	r.heartbeatAndHandleCommands(context.Background())
	if !r.Config.RemoteConfig.Paused {
		t.Fatal("pause never applied")
	}
	r.heartbeatAndHandleCommands(context.Background())
	if !r.Config.RemoteConfig.Paused {
		t.Fatal("pause command undone at next heartbeat")
	}
}
