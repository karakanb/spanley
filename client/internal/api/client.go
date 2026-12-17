package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/karakanb/spanley/client/internal/config"
)

type RateLimitError struct {
	RetryAfter time.Duration
	Body       string
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("rate limited by server (retry after %s): %s", e.RetryAfter, e.Body)
}

// ErrPaused means the organization paused collection on this device; the server stored nothing.
var ErrPaused = errors.New("collection is paused for this device by the organization")

type Client struct {
	BeforeUpload func() error
	BaseURL      string
	Token        string
	HTTP         *http.Client
}

func safeURL(u *url.URL) bool {
	if u.User != nil || u.Hostname() == "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()))
}

type secureTransport struct{}

func (secureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !safeURL(r.URL) {
		return nil, errors.New("Spanley requires HTTPS outside loopback")
	}
	return http.DefaultTransport.RoundTrip(r)
}

func NewClient(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP: &http.Client{
			Transport:     secureTransport{},
			Timeout:       45 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

type DeviceAuthStartRequest struct {
	Hostname      string   `json:"hostname"`
	OS            string   `json:"os"`
	Arch          string   `json:"arch"`
	OSUsername    string   `json:"os_username"`
	GitEmail      string   `json:"git_email"`
	DaemonVersion string   `json:"daemon_version"`
	Scopes        []string `json:"scopes"`
}

type DeviceAuthStartResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type DeviceAuthPollResponse struct {
	Status        string              `json:"status"`
	Error         string              `json:"error"`
	DeviceToken   string              `json:"device_token"`
	DeviceID      int64               `json:"device_id"`
	DeviceName    string              `json:"device_name"`
	Scopes        []string            `json:"scopes"`
	WatchedAgents []string            `json:"watched_agents"`
	RemoteConfig  config.RemoteConfig `json:"remote_config"`
	Organization  struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Slug string `json:"slug"`
	} `json:"organization"`
}

type EnrollRequest struct {
	EnrollmentToken string `json:"enrollment_token"`
	Name            string `json:"name"`
	Hostname        string `json:"hostname"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	OSUsername      string `json:"os_username"`
	GitEmail        string `json:"git_email"`
	DaemonVersion   string `json:"daemon_version"`
}

type IngestEvent struct {
	EventKey         string          `json:"event_key"`
	Sequence         int64           `json:"sequence"`
	EventType        string          `json:"event_type"`
	Role             string          `json:"role,omitempty"`
	Model            string          `json:"model,omitempty"`
	ToolName         string          `json:"tool_name,omitempty"`
	ToolCalls        int             `json:"tool_calls,omitempty"`
	ContentPreview   string          `json:"content_preview,omitempty"`
	InputTokens      int64           `json:"input_tokens,omitempty"`
	OutputTokens     int64           `json:"output_tokens,omitempty"`
	CacheReadTokens  int64           `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int64           `json:"cache_write_tokens,omitempty"`
	SourceOffset     int64           `json:"source_offset"`
	OccurredAt       *time.Time      `json:"occurred_at,omitempty"`
	RawPayload       json.RawMessage `json:"raw_payload"`
}

type IngestSession struct {
	AgentType         string         `json:"agent_type"`
	ExternalSessionID string         `json:"external_session_id"`
	Title             string         `json:"title,omitempty"`
	SourcePath        string         `json:"source_path"`
	WorkingDirectory  string         `json:"working_directory,omitempty"`
	ProjectName       string         `json:"project_name,omitempty"`
	GitRepo           string         `json:"git_repo,omitempty"`
	GitBranch         string         `json:"git_branch,omitempty"`
	ModelName         string         `json:"model_name,omitempty"`
	AgentVersion      string         `json:"agent_version,omitempty"`
	Status            string         `json:"status,omitempty"`
	StartedAt         *time.Time     `json:"started_at,omitempty"`
	LastActivityAt    *time.Time     `json:"last_activity_at,omitempty"`
	Metadata          map[string]any `json:"metadata,omitempty"`
	Events            []IngestEvent  `json:"events"`
}

type IngestBatchRequest struct {
	Sessions []IngestSession `json:"sessions"`
}

type IngestBatchResponse struct {
	OK               bool   `json:"ok"`
	Status           string `json:"status,omitempty"`
	SessionsUpserted int    `json:"sessions_upserted"`
	EventsInserted   int    `json:"events_inserted"`
	EventsUpdated    int    `json:"events_updated"`
	EventsSkipped    int    `json:"events_skipped"`
	BytesStored      int64  `json:"bytes_stored"`
	StorageDriver    string `json:"storage_driver"`
}

type PendingCommand struct {
	ID          int64          `json:"id"`
	CommandType string         `json:"command_type"`
	Payload     map[string]any `json:"payload"`
}

type HeartbeatResponse struct {
	AuthoritativePause bool                `json:"authoritative_pause"`
	OK                 bool                `json:"ok"`
	DeviceID           int64               `json:"device_id"`
	Status             string              `json:"status"`
	Organization       string              `json:"organization"`
	RemoteConfig       config.RemoteConfig `json:"remote_config"`
	WatchedAgents      []string            `json:"watched_agents"`
	PendingCommands    []PendingCommand    `json:"pending_commands"`
}

func (c *Client) Health(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/health", nil, &out, false); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) StartDeviceAuth(ctx context.Context, req DeviceAuthStartRequest) (*DeviceAuthStartResponse, error) {
	var out DeviceAuthStartResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/device/start", req, &out, false); err != nil {
		return nil, err
	}
	if out.DeviceCode == "" || out.UserCode == "" || out.ExpiresIn <= 0 || out.VerificationURIComplete == "" {
		return nil, errors.New("incomplete device authorization response")
	}
	// This URL is handed to the OS browser launcher.
	link, err := url.Parse(out.VerificationURIComplete)
	if err != nil || !safeURL(link) {
		return nil, errors.New("invalid verification URL")
	}
	return &out, nil
}

func (c *Client) PollDeviceAuth(ctx context.Context, deviceCode string) (*DeviceAuthPollResponse, int, error) {
	bodyBytes, _ := json.Marshal(map[string]string{"device_code": deviceCode})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/auth/device/poll", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	var out DeviceAuthPollResponse
	out.RemoteConfig.RedactSecrets = true
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("decode device authorization: %w", err)
	}
	if resp.StatusCode == http.StatusOK && (out.Status != "approved" || !out.validEnrollment()) {
		return nil, resp.StatusCode, errors.New("invalid device authorization response")
	}
	return &out, resp.StatusCode, nil
}

func (out DeviceAuthPollResponse) validEnrollment() bool {
	return out.DeviceID > 0 && out.Organization.ID > 0 && strings.TrimSpace(out.DeviceToken) != ""
}

func (c *Client) Enroll(ctx context.Context, req EnrollRequest) (*DeviceAuthPollResponse, error) {
	var out DeviceAuthPollResponse
	out.RemoteConfig.RedactSecrets = true
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/enroll", req, &out, false); err != nil {
		return nil, err
	}
	if !out.validEnrollment() {
		return nil, errors.New("incomplete device enrollment response")
	}
	return &out, nil
}

func (c *Client) IngestBatch(ctx context.Context, req IngestBatchRequest) (*IngestBatchResponse, error) {
	const maxRetries = 6
	total := 0
	for _, s := range req.Sessions {
		total += len(s.Events)
	}
	path := "/api/v1/ingest/batch"
	if total == 1 {
		for _, s := range req.Sessions {
			if len(s.Events) == 1 && len(s.Events[0].RawPayload) > 2<<20 {
				path = "/api/v1/ingest/large"
			}
		}
	}
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if c.BeforeUpload != nil {
			if err := c.BeforeUpload(); err != nil {
				return nil, err
			}
		}
		var out IngestBatchResponse
		err := c.doJSON(ctx, http.MethodPost, path, req, &out, true)
		if err == nil {
			if out.Status == "paused" { // servers before 423 answered a paused device with 202
				return nil, ErrPaused
			}
			if !out.OK || out.SessionsUpserted != len(req.Sessions) || out.EventsInserted < 0 || out.EventsUpdated < 0 || out.EventsSkipped < 0 ||
				out.EventsInserted > total || out.EventsUpdated > total || out.EventsSkipped > total || out.EventsInserted+out.EventsUpdated+out.EventsSkipped != total {
				return nil, fmt.Errorf("incomplete ingest acknowledgement for %d sessions and %d events", len(req.Sessions), total)
			}
			return &out, nil
		}
		var rlErr *RateLimitError
		if errors.As(err, &rlErr) && attempt < maxRetries {
			wait := rlErr.RetryAfter
			if wait <= 0 {
				wait = time.Duration(attempt+1) * 5 * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
				continue
			}
		}
		return nil, err
	}
	return nil, fmt.Errorf("ingest batch exceeded retry limit")
}

func (c *Client) Heartbeat(ctx context.Context, version, osName, arch string, watched []string) (*HeartbeatResponse, error) {
	var out HeartbeatResponse
	out.RemoteConfig.RedactSecrets = true
	payload := map[string]any{
		"daemon_version": version,
		"os":             osName,
		"arch":           arch,
		"watched_agents": watched,
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/devices/heartbeat", payload, &out, false); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ReportCommandResult(ctx context.Context, cmdID int64, status, output string, exitCode int) error {
	payload := map[string]any{
		"status":    status,
		"output":    output,
		"exit_code": exitCode,
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/v1/devices/commands/%d/result", cmdID), payload, nil, false)
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, dst any, useGzip bool) error {
	var reqBody io.Reader
	if body != nil {
		var encoded bytes.Buffer
		encoder := json.NewEncoder(&encoded)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(body); err != nil {
			return err
		}
		raw := encoded.Bytes()
		if useGzip && len(raw) > 1024 {
			var buf bytes.Buffer
			buf.Grow(len(raw) / 4)
			gz, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
			if _, err := gz.Write(raw); err != nil {
				return err
			}
			if err := gz.Close(); err != nil {
				return err
			}
			reqBody = &buf
		} else {
			useGzip = false
			reqBody = bytes.NewReader(raw)
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reqBody)
	if err != nil {
		return err
	}
	httpReq.Header.Set("Accept", "application/json")
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if useGzip {
		httpReq.Header.Set("Content-Encoding", "gzip")
	}
	if c.Token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.Token)
	}

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		waitSec := 5
		if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
			if parsed, convErr := strconv.Atoi(ra); convErr == nil && parsed > 0 {
				waitSec = parsed
			}
		}
		return &RateLimitError{
			RetryAfter: time.Duration(waitSec) * time.Second,
			Body:       strings.TrimSpace(string(respBytes)),
		}
	}
	if resp.StatusCode == http.StatusLocked {
		return ErrPaused
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, path, strings.TrimSpace(string(respBytes)))
	}
	if dst != nil {
		if err := json.Unmarshal(respBytes, dst); err != nil {
			return fmt.Errorf("decode %s response: %w", path, err)
		}
	}
	return nil
}
