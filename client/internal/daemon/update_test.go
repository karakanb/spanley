package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/karakanb/spanley/client/internal/update"
)

func TestCheckForUpdateInstallsNewerRelease(t *testing.T) {
	r, exe := updatingRunner(t, "1.0.0")

	if _, err := r.checkForUpdate(context.Background()); !errors.Is(err, ErrRestart) {
		t.Fatalf("checkForUpdate() = %v, want ErrRestart", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != script("1.0.0") {
		t.Fatalf("binary not replaced: %q", got)
	}
}

func TestCheckForUpdateSkipsCurrentRelease(t *testing.T) {
	r, exe := updatingRunner(t, "0.9.0")

	next, err := r.checkForUpdate(context.Background())
	if err != nil || next < updateEvery {
		t.Fatalf("checkForUpdate() = %v, %v; want a later check", next, err)
	}
	if got, _ := os.ReadFile(exe); string(got) != script("0.9.0") {
		t.Fatal("binary changed although no newer release exists")
	}
}

func TestCheckForUpdateStopsForReadOnlyBinary(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	r, exe := updatingRunner(t, "1.0.0")
	dir := filepath.Dir(exe)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	if next, err := r.checkForUpdate(context.Background()); err != nil || next != 0 {
		t.Fatalf("checkForUpdate() = %v, %v; want checks to stop", next, err)
	}
}

func script(version string) string {
	return fmt.Sprintf("#!/bin/sh\necho 'spanley v%s (test)'\n", version)
}

// updatingRunner runs v0.9.0 against a fake GitHub whose latest release is latest.
func updatingRunner(t *testing.T, latest string) (*Runner, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("self-update is not supported on Windows")
	}
	asset := fmt.Sprintf("/acme/spanley/releases/download/v%s/spanley-%s-%s-%s", latest, latest, runtime.GOOS, runtime.GOARCH)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/acme/spanley/releases/latest":
			http.Redirect(w, r, "/acme/spanley/releases/tag/v"+latest, http.StatusFound)
		case asset:
			io.WriteString(w, script(latest))
		case asset + ".sigstore.json":
			io.WriteString(w, "{}")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	exe := filepath.Join(t.TempDir(), "spanley")
	if err := os.WriteFile(exe, []byte(script("0.9.0")), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &Runner{
		Version: "0.9.0",
		Logger:  log.New(io.Discard, "", 0),
		Updater: &update.Updater{
			Current:    "0.9.0",
			Executable: exe,
			Repo:       "acme/spanley",
			BaseURL:    srv.URL,
			HTTP:       http.DefaultClient,
			Verify:     func(context.Context, []byte, []byte, string, string) error { return nil },
		},
	}
	return r, exe
}
