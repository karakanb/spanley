package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/tracey-hq/tracey/client/internal/collectors"
	"github.com/tracey-hq/tracey/client/internal/config"
)

func TestHeartbeatCannotRestoreOldEnrollment(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, "config.json")
	statePath := filepath.Join(home, "state.json")
	st, _ := config.LoadState(statePath)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":true,"device_id":1,"remote_config":{"paused":false}}`))
	}))
	defer srv.Close()
	old := &config.Config{DeviceID: 1, OrgID: 1, ServerURL: srv.URL, DeviceToken: "old"}
	runner := New("test", cfgPath, statePath, old, st)
	current := &config.Config{DeviceID: 2, OrgID: 2, ServerURL: srv.URL, DeviceToken: "new"}
	if err := config.Save(cfgPath, current); err != nil {
		t.Fatal(err)
	}
	runner.heartbeatAndHandleCommands(context.Background())
	saved, err := config.Load(cfgPath)
	if err != nil || saved.DeviceID != 2 {
		t.Fatal("previous daemon replaced new credentials")
	}
	if _, err := runner.SyncOnce(context.Background(), collectors.Options{HomeDir: home}); err == nil {
		t.Fatal("old device continued syncing")
	}
}

func TestFailedSQLiteReadDoesNotAdvanceFingerprintOrReportSuccess(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("invalid sqlite file"), 0600); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(home, "state.json")
	st, _ := config.LoadState(statePath)
	runner := New("test", "", statePath, &config.Config{WatchedAgents: []string{"opencode"}}, st)
	for range 2 {
		res, err := runner.SyncOnce(context.Background(), collectors.Options{HomeDir: home})
		if err == nil || res.OK || st.Count() != 0 {
			t.Fatalf("failed collection returned err=%v ok=%v cursors=%d", err, res.OK, st.Count())
		}
	}
}
