package models

import (
	"slices"
	"time"

	"go.laravel.com/db"
)

const (
	ScopeIngestWrite = "ingest:write"
	ScopeConfigRead  = "config:read"
	ScopeCommandExec = "command:exec"
)

func AllDeviceScopes() []string {
	return []string{ScopeIngestWrite, ScopeConfigRead, ScopeCommandExec}
}

type EnrollmentToken struct {
	ID              int64             `json:"id"`
	OrganizationID  int64             `json:"organization_id"`
	CreatedByUserID *int64            `json:"created_by_user_id"`
	TeamID          *int64            `json:"team_id"`
	Name            string            `json:"name"`
	TokenPrefix     string            `json:"token_prefix"`
	TokenHash       string            `json:"-"`
	Scopes          db.JSON[[]string] `json:"scopes" db:",default"`
	MaxUses         *int              `json:"max_uses"`
	UsesCount       int               `json:"uses_count" db:",default"`
	ExpiresAt       *time.Time        `json:"expires_at"`
	RevokedAt       *time.Time        `json:"revoked_at"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

func (t EnrollmentToken) IsUsable(now time.Time) bool {
	if t.RevokedAt != nil {
		return false
	}
	if t.ExpiresAt != nil && now.After(*t.ExpiresAt) {
		return false
	}
	if t.MaxUses != nil && t.UsesCount >= *t.MaxUses {
		return false
	}
	return true
}

type DeviceAuthCode struct {
	ID                     int64             `json:"id"`
	DeviceCodeHash         string            `json:"-"`
	UserCode               string            `json:"user_code"`
	OrganizationID         *int64            `json:"organization_id"`
	UserID                 *int64            `json:"user_id"`
	Hostname               string            `json:"hostname"`
	OS                     string            `json:"os"`
	Arch                   string            `json:"arch"`
	OSUsername             string            `json:"os_username"`
	GitEmail               *string           `json:"git_email"`
	DaemonVersion          string            `json:"daemon_version" db:",default"`
	RequestedScopes        db.JSON[[]string] `json:"requested_scopes" db:",default"`
	Status                 string            `json:"status" db:",default"`
	ApprovedTokenEncrypted *string           `json:"-"`
	DeviceID               *int64            `json:"device_id"`
	ExpiresAt              time.Time         `json:"expires_at"`
	ApprovedAt             *time.Time        `json:"approved_at"`
	CreatedAt              time.Time         `json:"created_at"`
	UpdatedAt              time.Time         `json:"updated_at"`
}

type DeviceRemoteConfig struct {
	SyncIntervalSeconds int      `json:"sync_interval_seconds"`
	RedactSecrets       bool     `json:"redact_secrets"`
	AllowRemoteCommands bool     `json:"allow_remote_commands"`
	Paused              bool     `json:"paused"`
	CustomPaths         []string `json:"custom_paths,omitempty"`
}

func DefaultDeviceRemoteConfig() DeviceRemoteConfig {
	return DeviceRemoteConfig{
		SyncIntervalSeconds: 15,
		RedactSecrets:       true,
		AllowRemoteCommands: true,
		Paused:              false,
	}
}

type Device struct {
	ID                int64                       `json:"id"`
	OrganizationID    int64                       `json:"organization_id"`
	UserID            *int64                      `json:"user_id"`
	EnrollmentTokenID *int64                      `json:"enrollment_token_id"`
	Name              string                      `json:"name"`
	Hostname          string                      `json:"hostname"`
	OS                string                      `json:"os"`
	Arch              string                      `json:"arch"`
	OSUsername        string                      `json:"os_username"`
	GitEmail          *string                     `json:"git_email"`
	DaemonVersion     string                      `json:"daemon_version" db:",default"`
	TokenPrefix       string                      `json:"token_prefix"`
	TokenHash         string                      `json:"-"`
	Scopes            db.JSON[[]string]           `json:"scopes" db:",default"`
	Status            string                      `json:"status" db:",default"`
	WatchedAgents     db.JSON[[]string]           `json:"watched_agents" db:",default"`
	RemoteConfig      db.JSON[DeviceRemoteConfig] `json:"remote_config" db:",default"`
	LastSeenAt        *time.Time                  `json:"last_seen_at"`
	LastIP            *string                     `json:"last_ip"`
	TotalSessions     int64                       `json:"total_sessions" db:",default"`
	TotalEvents       int64                       `json:"total_events" db:",default"`
	TotalBytes        int64                       `json:"total_bytes" db:",default"`
	CreatedAt         time.Time                   `json:"created_at"`
	UpdatedAt         time.Time                   `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}

func (d Device) HasScope(scope string) bool {
	return slices.Contains(d.Scopes.V, scope)
}

type DeviceCommand struct {
	ID             int64                   `json:"id"`
	OrganizationID int64                   `json:"organization_id"`
	DeviceID       int64                   `json:"device_id"`
	IssuedByUserID *int64                  `json:"issued_by_user_id"`
	CommandType    string                  `json:"command_type"`
	Payload        db.JSON[map[string]any] `json:"payload" db:",default"`
	RequiredScope  string                  `json:"required_scope" db:",default"`
	Status         string                  `json:"status" db:",default"`
	Output         *string                 `json:"output"`
	ExitCode       *int                    `json:"exit_code"`
	DispatchedAt   *time.Time              `json:"dispatched_at"`
	CompletedAt    *time.Time              `json:"completed_at"`
	CreatedAt      time.Time               `json:"created_at"`
	UpdatedAt      time.Time               `json:"updated_at"`
}

func RemoteConfigFor(settings OrgSettings) DeviceRemoteConfig {
	cfg := DefaultDeviceRemoteConfig()
	if settings.DefaultSyncIntervalSeconds > 0 {
		cfg.SyncIntervalSeconds = settings.DefaultSyncIntervalSeconds
	}
	cfg.RedactSecrets = settings.RedactSecrets
	cfg.AllowRemoteCommands = settings.AllowRemoteCommands
	return cfg
}
