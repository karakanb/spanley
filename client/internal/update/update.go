// Package update replaces the running spanley binary with the latest signed GitHub release.
package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultRepo   = "karakanb/spanley"
	maxBinarySize = 200 << 20
	maxBundleSize = 1 << 20
)

// ErrNotWritable means the binary is owned by someone else, such as root after an MDM install, so the
// daemon must leave updates to whoever installed it.
var ErrNotWritable = errors.New("binary is not writable by this user")

var semver = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)$`)

type Updater struct {
	Current    string // running version, without the leading v
	Executable string // absolute path of the binary to replace
	Repo       string
	BaseURL    string // https://github.com, overridden in tests
	HTTP       *http.Client
	// Verify checks a Sigstore bundle against the artifact it signs and the release tag it came from.
	Verify func(ctx context.Context, artifact, bundle []byte, repo, version string) error
}

// New returns an updater for the running binary that verifies releases with Sigstore.
func New(current, cacheDir string) (*Updater, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return nil, err
	}
	return &Updater{
		Current:    current,
		Executable: exe,
		Repo:       DefaultRepo,
		BaseURL:    "https://github.com",
		HTTP:       &http.Client{Timeout: 5 * time.Minute},
		Verify:     SigstoreVerifier(cacheDir),
	}, nil
}

// Latest returns the newest published, non-prerelease version. It reads the redirect target of
// /releases/latest instead of calling the GitHub API, which rate-limits unauthenticated clients sharing an IP.
func (u *Updater) Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, fmt.Sprintf("%s/%s/releases/latest", u.BaseURL, u.Repo), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "spanley/"+u.Current)
	client := *u.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode/100 != 3 || !strings.Contains(loc, "/releases/tag/") {
		return "", fmt.Errorf("no published release found (HTTP %d)", resp.StatusCode)
	}
	version := strings.TrimPrefix(path.Base(loc), "v")
	if !semver.MatchString(version) {
		return "", fmt.Errorf("latest release tag %q is not a version", path.Base(loc))
	}
	return version, nil
}

// Newer reports whether latest is a higher version than current. Builds without a release version, such
// as local `go build` binaries reporting "dev", are never updated.
func Newer(latest, current string) bool {
	l, c := parse(latest), parse(current)
	if l == nil || c == nil {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func parse(v string) []int {
	m := semver.FindStringSubmatch(strings.TrimPrefix(v, "v"))
	if m == nil {
		return nil
	}
	out := make([]int, 3)
	for i := range out {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out
}

// Apply downloads version for this platform, verifies its signature, checks that it runs and reports the
// expected version, and then atomically renames it over the executable. The running process keeps the
// old file open; the caller restarts to pick up the new one.
func (u *Updater) Apply(ctx context.Context, version string) error {
	if runtime.GOOS == "windows" {
		return errors.New("self-update is not supported on Windows")
	}
	if !semver.MatchString(version) {
		return fmt.Errorf("invalid version %q", version)
	}
	stage, err := u.stageFile()
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()

	asset := fmt.Sprintf("spanley-%s-%s-%s", version, runtime.GOOS, runtime.GOARCH)
	bin, err := u.download(ctx, version, asset, maxBinarySize)
	if err != nil {
		return err
	}
	bundle, err := u.download(ctx, version, asset+".sigstore.json", maxBundleSize)
	if err != nil {
		return err
	}
	if err := u.Verify(ctx, bin, bundle, u.Repo, version); err != nil {
		return fmt.Errorf("signature verification failed for %s: %w", asset, err)
	}

	if _, err := stage.Write(bin); err != nil {
		return err
	}
	if err := stage.Chmod(0o755); err != nil {
		return err
	}
	if err := stage.Close(); err != nil {
		return err
	}
	if err := checkRuns(ctx, stage.Name(), version); err != nil {
		return err
	}
	return os.Rename(stage.Name(), u.Executable)
}

// stageFile creates the new binary next to the old one, so the final rename stays on one filesystem.
func (u *Updater) stageFile() (*os.File, error) {
	dir := filepath.Dir(u.Executable)
	if err := ownedByMe(u.Executable); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, ".spanley-update-*")
	if errors.Is(err, os.ErrPermission) {
		return nil, fmt.Errorf("%w: cannot write to %s", ErrNotWritable, dir)
	}
	return f, err
}

func (u *Updater) download(ctx context.Context, version, name string, limit int64) ([]byte, error) {
	url := fmt.Sprintf("%s/%s/releases/download/v%s/%s", u.BaseURL, u.Repo, version, name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "spanley/"+u.Current)
	resp, err := u.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: HTTP %d", name, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", name, err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("download %s: larger than %d bytes", name, limit)
	}
	return b, nil
}

// checkRuns guards against a release asset that cannot start here, which would otherwise leave the
// service crash-looping on a binary it can no longer update.
func checkRuns(ctx context.Context, bin, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version").Output()
	if err != nil {
		return fmt.Errorf("new binary failed to run: %w", err)
	}
	if !bytes.Contains(out, []byte("spanley v"+version+" ")) {
		return fmt.Errorf("new binary reports %q, expected v%s", strings.TrimSpace(string(out)), version)
	}
	return nil
}
