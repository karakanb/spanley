// Package telemetry sends anonymous usage events so the maintainers can count active servers and see
// which features are used. An event is its name, the operating system and a random-looking server ID,
// and never says anything about organizations, users, devices or sessions.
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
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.laravel.com/config"
)

// Key is the write key set in official release images. Without it, as in source builds, nothing is sent.
var Key string

const endpoint = "https://events.getbruin.com/events"

type Client struct {
	url, key, serverID string
	http               *http.Client
	// slots bounds the events in flight; more are dropped rather than queued.
	slots chan struct{}
	last  sync.Map
}

var current atomic.Pointer[Client]

// Configure sets up sending for this process, or turns it off.
func Configure(env *config.Env, production bool) {
	appKey := env.String("APP_KEY", "")
	if Key == "" || !production || appKey == "" || optedOut(env) {
		current.Store(nil)
		return
	}
	current.Store(NewClient(endpoint, Key, appKey))
}

// Enabled reports whether this process sends events.
func Enabled() bool { return current.Load() != nil }

// Use replaces the client, for tests.
func Use(c *Client) { current.Store(c) }

func NewClient(url, key, appKey string) *Client {
	// The app key is shared by all of a server's processes and never leaves it; the hash cannot be reversed.
	mac := hmac.New(sha256.New, []byte(appKey))
	mac.Write([]byte("spanley-telemetry"))
	return &Client{
		url: url, key: key, serverID: hex.EncodeToString(mac.Sum(nil))[:32],
		http: &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		slots: make(chan struct{}, 8),
	}
}

func optedOut(env *config.Env) bool {
	switch strings.ToLower(strings.TrimSpace(env.String("DO_NOT_TRACK", ""))) {
	case "", "0", "false":
	default:
		return true
	}
	switch strings.ToLower(strings.TrimSpace(env.String("SPANLEY_TELEMETRY", ""))) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

// Alive reports that the server is running. Failures are ignored, since telemetry must never matter.
func Alive(ctx context.Context) error {
	if c := current.Load(); c != nil {
		_ = c.send(ctx, "server.alive")
	}
	return nil
}

// Track reports in the background that an action happened. The action must be a fixed name.
func Track(action string) {
	c := current.Load()
	if c == nil {
		return
	}
	select {
	case c.slots <- struct{}{}:
		go func() {
			defer func() { <-c.slots }()
			_ = c.send(context.Background(), "server."+action)
		}()
	default:
	}
}

// TrackHourly is Track for frequent actions: each server process reports them at most once an hour.
func TrackHourly(action string) {
	c := current.Load()
	if c == nil {
		return
	}
	now := time.Now()
	prev, seen := c.last.LoadOrStore(action, now)
	if seen && (now.Sub(prev.(time.Time)) < time.Hour || !c.last.CompareAndSwap(action, prev, now)) {
		return
	}
	Track(action)
}

func (c *Client) send(ctx context.Context, event string) error {
	body, err := json.Marshal(map[string]any{"payload": map[string]string{
		"event":     event,
		"server_id": c.serverID,
		"os":        runtime.GOOS,
	}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Token", c.key)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("telemetry: %s", resp.Status)
	}
	return nil
}
