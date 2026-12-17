package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type RemoteConfig struct {
	SyncIntervalSeconds int      `json:"sync_interval_seconds"`
	RedactSecrets       bool     `json:"redact_secrets"`
	AllowRemoteCommands bool     `json:"allow_remote_commands"`
	Paused              bool     `json:"paused"`
	CustomPaths         []string `json:"custom_paths,omitempty"`
}

type Config struct {
	CommandPaused bool         `json:"command_paused,omitempty"`
	ServerURL     string       `json:"server_url"`
	DeviceToken   string       `json:"device_token"`
	DeviceID      int64        `json:"device_id"`
	DeviceName    string       `json:"device_name"`
	OrgID         int64        `json:"org_id"`
	OrgName       string       `json:"org_name"`
	OrgSlug       string       `json:"org_slug"`
	Scopes        []string     `json:"scopes"`
	WatchedAgents []string     `json:"watched_agents"`
	RemoteConfig  RemoteConfig `json:"remote_config"`
}

func DefaultWatchedAgents() []string {
	return []string{"claude_code", "claude_cowork", "antigravity", "codex", "opencode"}
}

func DefaultConfigPath() string {
	if p := os.Getenv("SPANLEY_CONFIG"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "spanley", "config.json")
}

func DefaultStatePath() string {
	if p := os.Getenv("SPANLEY_STATE"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "spanley", "state.json")
}

func Load(path string) (*Config, error) {
	if path == "" {
		path = DefaultConfigPath()
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	cfg.RemoteConfig.RedactSecrets = true
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, err
	}
	if cfg.DeviceID <= 0 || cfg.OrgID <= 0 || strings.TrimSpace(cfg.DeviceToken) == "" || strings.TrimSpace(cfg.ServerURL) == "" {
		return nil, errors.New("incomplete device enrollment")
	}
	if len(cfg.WatchedAgents) == 0 {
		cfg.WatchedAgents = DefaultWatchedAgents()
	}
	if cfg.RemoteConfig.SyncIntervalSeconds <= 0 {
		cfg.RemoteConfig.SyncIntervalSeconds = 15
	}
	return &cfg, nil
}

var ErrEnrollmentChanged = errors.New("device enrollment changed, restart the daemon")

func CheckEnrollment(path string, cfg *Config) error {
	current, err := Load(path)
	if err != nil {
		return fmt.Errorf("read device enrollment: %w", err)
	}
	if current.ServerURL != cfg.ServerURL || current.OrgID != cfg.OrgID || current.DeviceID != cfg.DeviceID || current.DeviceToken != cfg.DeviceToken {
		return ErrEnrollmentChanged
	}
	return nil
}

// Lock a stable sibling file because the data file is replaced by rename.
// Closing the descriptor releases the lock, including on process exit.
func lock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = tryLock(file); err != nil {
		file.Close()
		return nil, fmt.Errorf("cannot lock %s (another Spanley process may be active): %w", path, err)
	}
	return file, nil
}

func Save(path string, cfg *Config) error       { return save(path, cfg, false) }
func SavePolicy(path string, cfg *Config) error { return save(path, cfg, true) }

func save(path string, cfg *Config, policyOnly bool) error {
	if path == "" {
		path = DefaultConfigPath()
	}
	file, err := lock(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if policyOnly {
		if err := CheckEnrollment(path, cfg); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	// The daemon saves after every heartbeat; skip the write when nothing changed.
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b) {
		return nil
	}
	return writeAtomic(path, b)
}

// writeAtomic replaces path with b via a synced temp file, so a crash leaves either the old or the new file.
func writeAtomic(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// FileCursor tracks incremental reading progress for a JSONL trace file or SQLite table.
// It is comparable with ==, which State uses to skip writes when nothing moved.
type FileCursor struct {
	ByteOffset    int64  `json:"byte_offset"`
	LineNumber    int64  `json:"line_number"`
	ModTimeUnix   int64  `json:"mod_time_unix"`
	SessionID     string `json:"session_id,omitempty"`
	WatermarkTime int64  `json:"watermark_time,omitempty"`
	LastID        string `json:"last_id,omitempty"`
	LastModel     string `json:"last_model,omitempty"`

	// SeenSize and ModTimeNano are the file's size and mtime when it was last read, so an unchanged file is
	// skipped without opening it (also while its last line is still being written).
	SeenSize    int64 `json:"seen_size,omitempty"`
	ModTimeNano int64 `json:"mod_time_nano,omitempty"`
	// Tail holds the bytes just before ByteOffset (hex); a mismatch means the file was rewritten in place.
	Tail string `json:"tail,omitempty"`
	// Fingerprint identifies the state of a database source (sizes and mtimes of its files).
	Fingerprint string `json:"fingerprint,omitempty"`

	// Codex: whether the rollout has token_usage_record rows, and the last cumulative token_count totals
	// (input, output, cache read, cache write). Claude uses the same totals for LastID’s streamed response.
	UsageRecords bool     `json:"usage_records,omitempty"`
	Totals       [4]int64 `json:"totals,omitzero"`
}

// ErrCorruptState is returned with a usable empty State when the state file could not be parsed.
var ErrCorruptState = errors.New("state file is corrupt")

// State persists incremental cursors atomically across daemon restarts.
type State struct {
	mu          sync.Mutex
	path        string
	dirty       bool
	Destination string                `json:"destination,omitempty"`
	Cursors     map[string]FileCursor `json:"cursors"`
}

func LoadState(path string) (*State, error) {
	if path == "" {
		path = DefaultStatePath()
	}
	st, err := InspectState(path)
	if !errors.Is(err, ErrCorruptState) {
		return st, err
	}
	// Another writer may have atomically repaired the file since the failed read.
	file, err := lock(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readState(path, true)
}

// InspectState never renames or rewrites files, even after a decoding error.
func InspectState(path string) (*State, error) { return readState(path, false) }

func readState(path string, recoverCorrupt bool) (*State, error) {
	if path == "" {
		path = DefaultStatePath()
	}
	st := &State{
		path:    path,
		Cursors: map[string]FileCursor{},
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(b, st); err != nil {
		// Keep the unreadable file for inspection instead of silently starting over: re-reading every source
		// is safe (the server dedupes events) but slow, so the caller should know it is happening.
		if !recoverCorrupt {
			return nil, fmt.Errorf("%w: %v", ErrCorruptState, err)
		}
		aside := fmt.Sprintf("%s.corrupt-%d", path, time.Now().UnixNano())
		if renameErr := os.Rename(path, aside); renameErr != nil {
			return nil, fmt.Errorf("preserve corrupt state: %w", renameErr)
		}
		return &State{path: path, Cursors: map[string]FileCursor{}}, fmt.Errorf("%w (%v); moved it to %s and starting from scratch", ErrCorruptState, err, aside)
	}
	if st.Cursors == nil {
		st.Cursors = map[string]FileCursor{}
	}
	return st, nil
}

// BeginSync serializes cursor writers across CLI and daemon processes. Always
// read the last committed checkpoint after acquiring the lock.
func (s *State) BeginSync(cfg *Config) (*os.File, error) {
	file, err := lock(s.path)
	if err != nil {
		return nil, err
	}
	fresh, err := InspectState(s.path)
	if err != nil {
		file.Close()
		return nil, err
	}
	destination := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d", strings.TrimRight(cfg.ServerURL, "/"), cfg.OrgID))))
	if fresh.Destination != "" && fresh.Destination != destination {
		file.Close()
		return nil, errors.New("cursor state belongs to another server or organization; use its original configuration or choose a separate --state file to sync history to the new destination")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Cursors = fresh.Cursors
	s.Destination = destination
	s.dirty = fresh.Destination == "" && len(s.Cursors) > 0
	return file, nil
}

func (s *State) Get(key string) FileCursor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Cursors[key]
}

func (s *State) Set(key string, cur FileCursor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.Cursors[key]; ok && old == cur {
		return
	}
	s.Cursors[key] = cur
	s.dirty = true
}

// Prune drops the cursors keep rejects, e.g. those of trace files that no longer exist.
func (s *State) Prune(keep func(key string) bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k := range s.Cursors {
		if !keep(k) {
			delete(s.Cursors, k)
			n++
		}
	}
	if n > 0 {
		s.dirty = true
	}
	return n
}

// Keys lists the cursor keys.
func (s *State) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.Cursors))
	for k := range s.Cursors {
		keys = append(keys, k)
	}
	return keys
}

func (s *State) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Cursors)
}

// Save writes the state if any cursor changed since the last save.
func (s *State) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := writeAtomic(s.path, b); err != nil {
		return err
	}
	s.dirty = false
	return nil
}
