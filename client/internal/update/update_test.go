package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"0.2.0", "0.1.9", true},
		{"1.0.0", "0.99.99", true},
		{"0.1.10", "0.1.9", true},
		{"0.1.0", "0.1.0", false},
		{"0.1.0", "0.2.0", false},
		{"0.2.0", "dev", false},
		{"0.2.0", "0.1.0-rc.1", false},
		{"garbage", "0.1.0", false},
	} {
		if got := Newer(tc.latest, tc.current); got != tc.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}

func TestLatestReadsReleaseRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/acme/spanley/releases/latest" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/acme/spanley/releases/tag/v1.4.2", http.StatusFound)
	}))
	defer srv.Close()

	got, err := testUpdater(t, srv.URL).Latest(context.Background())
	if err != nil || got != "1.4.2" {
		t.Fatalf("Latest() = %q, %v", got, err)
	}
}

func TestLatestWithoutReleases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/acme/spanley/releases", http.StatusFound)
	}))
	defer srv.Close()

	if _, err := testUpdater(t, srv.URL).Latest(context.Background()); err == nil {
		t.Fatal("expected an error when there is no release tag")
	}
}

func TestApplyReplacesBinary(t *testing.T) {
	srv := releaseServer(t, "1.0.0", fakeBinary("1.0.0"))
	u := testUpdater(t, srv.URL)
	var verified []byte
	u.Verify = func(_ context.Context, artifact, bundle []byte, repo, version string) error {
		if string(bundle) != "bundle" || repo != "acme/spanley" || version != "1.0.0" {
			t.Errorf("Verify got bundle=%q repo=%q version=%q", bundle, repo, version)
		}
		verified = artifact
		return nil
	}

	if err := u.Apply(context.Background(), "1.0.0"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(u.Executable)
	if string(got) != fakeBinary("1.0.0") || string(verified) != fakeBinary("1.0.0") {
		t.Fatalf("binary not replaced with the verified download: %q", got)
	}
	assertNoLeftovers(t, u.Executable)
}

func TestApplyKeepsBinaryWhenVerificationFails(t *testing.T) {
	srv := releaseServer(t, "1.0.0", fakeBinary("1.0.0"))
	u := testUpdater(t, srv.URL)
	u.Verify = func(context.Context, []byte, []byte, string, string) error { return errors.New("bad signature") }

	if err := u.Apply(context.Background(), "1.0.0"); err == nil {
		t.Fatal("expected verification error")
	}
	assertUnchanged(t, u.Executable)
}

func TestApplyKeepsBinaryWhenNewVersionDoesNotRun(t *testing.T) {
	srv := releaseServer(t, "1.0.0", fakeBinary("0.9.0"))
	u := testUpdater(t, srv.URL)

	if err := u.Apply(context.Background(), "1.0.0"); err == nil {
		t.Fatal("expected an error for a binary reporting the wrong version")
	}
	assertUnchanged(t, u.Executable)
}

func TestApplyRefusesBinaryInReadOnlyDirectory(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	srv := releaseServer(t, "1.0.0", fakeBinary("1.0.0"))
	u := testUpdater(t, srv.URL)
	dir := filepath.Dir(u.Executable)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	if err := u.Apply(context.Background(), "1.0.0"); !errors.Is(err, ErrNotWritable) {
		t.Fatalf("Apply() = %v, want ErrNotWritable", err)
	}
	assertUnchanged(t, u.Executable)
}

const oldBinary = "#!/bin/sh\necho 'spanley v0.9.0 (test)'\n"

func fakeBinary(version string) string {
	return fmt.Sprintf("#!/bin/sh\necho 'spanley v%s (test)'\n", version)
}

func testUpdater(t *testing.T, baseURL string) *Updater {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("self-update is not supported on Windows")
	}
	exe := filepath.Join(t.TempDir(), "spanley")
	if err := os.WriteFile(exe, []byte(oldBinary), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Updater{
		Current:    "0.9.0",
		Executable: exe,
		Repo:       "acme/spanley",
		BaseURL:    baseURL,
		HTTP:       http.DefaultClient,
		Verify:     func(context.Context, []byte, []byte, string, string) error { return nil },
	}
}

func releaseServer(t *testing.T, version, binary string) *httptest.Server {
	t.Helper()
	asset := fmt.Sprintf("/acme/spanley/releases/download/v%s/spanley-%s-%s-%s", version, version, runtime.GOOS, runtime.GOARCH)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case asset:
			io.WriteString(w, binary)
		case asset + ".sigstore.json":
			io.WriteString(w, "bundle")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func assertUnchanged(t *testing.T, exe string) {
	t.Helper()
	if got, _ := os.ReadFile(exe); string(got) != oldBinary {
		t.Fatalf("binary changed: %q", got)
	}
	assertNoLeftovers(t, exe)
}

func assertNoLeftovers(t *testing.T, exe string) {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Dir(exe))
	if len(entries) != 1 {
		t.Fatalf("staging files left behind: %v", entries)
	}
}
