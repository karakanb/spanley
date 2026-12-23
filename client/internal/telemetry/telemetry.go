// Package telemetry sends an anonymous sign of life so the maintainers can count active installs.
// It reports the operating system and a one-way hash of the machine ID, and nothing about sessions,
// users or the server the daemon is enrolled with.
package telemetry

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Key is the write key set in official release builds. Without it, as in source builds, nothing is sent.
var Key string

const (
	endpoint   = "https://events.getbruin.com/events"
	every      = 3 * time.Hour
	retryAfter = 10 * time.Minute
)

type Pinger struct {
	url, key, machineID string
	// stamp's modification time records the last ping, so restarts do not add extra ones.
	stamp   string
	retryAt time.Time
	http    *http.Client
}

// New returns nil, which never sends anything, when telemetry is turned off or this is not an official build.
func New(dataDir string) (*Pinger, error) {
	if Key == "" || optedOut() {
		return nil, nil
	}
	id, err := machineID()
	if err != nil {
		return nil, fmt.Errorf("read machine ID: %w", err)
	}
	return newPinger(endpoint, Key, id, dataDir), nil
}

func newPinger(url, key, id, dataDir string) *Pinger {
	return &Pinger{
		url: url, key: key, machineID: anonymize(id),
		stamp: filepath.Join(dataDir, "telemetry"),
		http: &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// optedOut follows https://consoledonottrack.com as well as Spanley's own setting.
func optedOut() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("DO_NOT_TRACK"))) {
	case "", "0", "false":
	default:
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SPANLEY_TELEMETRY"))) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

// anonymize keys the hash with the ID, so the result cannot be turned back into it or matched with
// what other software derives from the same machine.
func anonymize(id string) string {
	mac := hmac.New(sha256.New, []byte(strings.ToLower(strings.TrimSpace(id))))
	mac.Write([]byte("spanley-telemetry"))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// Tick pings if one is due. It compares wall-clock times because timers stop while a laptop sleeps.
func (p *Pinger) Tick(ctx context.Context, now time.Time) {
	if p == nil {
		return
	}
	now = now.Round(0)
	if now.Before(p.retryAt) {
		return
	}
	if info, err := os.Stat(p.stamp); err == nil {
		if since := now.Sub(info.ModTime()); since >= 0 && since < every {
			return
		}
	}
	// Set first, so neither an unreachable endpoint nor an unwritable stamp causes a ping on every tick.
	p.retryAt = now.Add(retryAfter)
	if p.send(ctx) != nil {
		return
	}
	p.retryAt = now.Add(every)
	if err := os.WriteFile(p.stamp, nil, 0o600); err == nil {
		_ = os.Chtimes(p.stamp, now, now)
	}
}

func (p *Pinger) send(ctx context.Context) error {
	body, err := json.Marshal(map[string]any{"payload": map[string]string{
		"event":      "daemon.alive",
		"machine_id": p.machineID,
		"os":         runtime.GOOS,
	}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Token", p.key)
	resp, err := p.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("telemetry: %s", resp.Status)
	}
	return nil
}
