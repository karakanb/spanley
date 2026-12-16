package config

import (
	"path/filepath"
	"testing"
)

func TestSyncLockReloadsLatestCheckpointAndGuardsDestination(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	cfg := &Config{ServerURL: "https://example.invalid", OrgID: 1}
	a, err := LoadState(p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadState(p)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := a.BeginSync(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if another, err := b.BeginSync(cfg); err == nil {
		another.Close()
		t.Fatal("two syncs acquired the same state file")
	}
	a.Set("source", FileCursor{ByteOffset: 12})
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	cfg.DeviceID = 2
	lock, err = b.BeginSync(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if b.Get("source").ByteOffset != 12 {
		t.Error("second process used its stale cursors")
	}
	lock.Close()
	cfg.OrgID = 2
	if lock, err := b.BeginSync(cfg); err == nil {
		lock.Close()
		t.Fatal("different organization reused a checkpoint")
	}
	cfg.OrgID = 1
	cfg.ServerURL = "https://second.example.invalid"
	if lock, err := b.BeginSync(cfg); err == nil {
		lock.Close()
		t.Fatal("different server reused a checkpoint")
	}
}
