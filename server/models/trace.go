package models

import (
	"encoding/json"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/numeric"
)

const (
	AgentClaudeCode   = "claude_code"
	AgentClaudeCowork = "claude_cowork"
	AgentAntigravity  = "antigravity"
	AgentCodex        = "codex"
	AgentOpenCode     = "opencode"
)

func AllAgentTypes() []string {
	return []string{
		AgentClaudeCode,
		AgentClaudeCowork,
		AgentAntigravity,
		AgentCodex,
		AgentOpenCode,
	}
}

func IsValidAgentType(agent string) bool {
	switch agent {
	case AgentClaudeCode, AgentClaudeCowork, AgentAntigravity, AgentCodex, AgentOpenCode:
		return true
	default:
		return false
	}
}

type TraceSession struct {
	ID                 int64                   `json:"id"`
	OrganizationID     int64                   `json:"organization_id"`
	DeviceID           *int64                  `json:"device_id"`
	UserID             *int64                  `json:"user_id"`
	TeamID             *int64                  `json:"team_id"`
	AgentType          string                  `json:"agent_type"`
	ExternalSessionID  string                  `json:"external_session_id"`
	Title              *string                 `json:"title"`
	SourcePath         string                  `json:"source_path"`
	WorkingDirectory   *string                 `json:"working_directory"`
	ProjectName        *string                 `json:"project_name"`
	GitRepo            *string                 `json:"git_repo"`
	GitBranch          *string                 `json:"git_branch"`
	ModelName          *string                 `json:"model_name"`
	AgentVersion       *string                 `json:"agent_version"`
	Status             string                  `json:"status" db:",default"`
	EventCount         int64                   `json:"event_count" db:",default"`
	TurnCount          int64                   `json:"turn_count" db:",default"`
	ToolCallCount      int64                   `json:"tool_call_count" db:",default"`
	InputTokens        int64                   `json:"input_tokens" db:",default"`
	OutputTokens       int64                   `json:"output_tokens" db:",default"`
	CacheReadTokens    int64                   `json:"cache_read_tokens" db:",default"`
	CacheWriteTokens   int64                   `json:"cache_write_tokens" db:",default"`
	EstimatedCostUSD   numeric.Decimal         `json:"estimated_cost_usd" db:",default"`
	RawBytes           int64                   `json:"raw_bytes" db:",default"`
	StorageDriver      string                  `json:"storage_driver" db:",default"`
	StorageKey         *string                 `json:"storage_key"`
	Metadata           db.JSON[map[string]any] `json:"metadata" db:",default"`
	SummaryTitle       *string                 `json:"summary_title"`
	Summary            *string                 `json:"summary"`
	SummaryOutcome     *string                 `json:"summary_outcome"`
	SummaryModel       *string                 `json:"summary_model"`
	SummarizedAt       *time.Time              `json:"summarized_at"`
	SummaryEventCount  *int64                  `json:"-"`
	SummaryAttemptedAt *time.Time              `json:"-"`
	StartedAt          time.Time               `json:"started_at" db:",default"`
	LastActivityAt     time.Time               `json:"last_activity_at" db:",default"`
	CreatedAt          time.Time               `json:"created_at"`
	UpdatedAt          time.Time               `json:"updated_at"`

	User   *User   `json:"user,omitzero" model:"belongs_to"`
	Device *Device `json:"device,omitzero" model:"belongs_to"`
	Team   *Team   `json:"team,omitzero" model:"belongs_to"`
}

// DisplayTitle is the summary's title, or else the one the agent or the first prompt gave the session.
func (s TraceSession) DisplayTitle() string {
	for _, title := range []*string{s.SummaryTitle, s.Title} {
		if title != nil && *title != "" {
			return *title
		}
	}
	return s.ExternalSessionID
}

type TraceEvent struct {
	PayloadDigest    string                    `json:"-" db:",default"`
	OffloadPending   bool                      `json:"-" db:",default"`
	ID               int64                     `json:"id"`
	OrganizationID   int64                     `json:"organization_id"`
	TraceSessionID   int64                     `json:"trace_session_id"`
	Sequence         int64                     `json:"sequence" db:",default"`
	EventKey         string                    `json:"event_key"`
	EventType        string                    `json:"event_type" db:",default"`
	Role             *string                   `json:"role"`
	Model            *string                   `json:"model"`
	ToolName         *string                   `json:"tool_name"`
	ToolCalls        int64                     `json:"tool_calls" db:",default"`
	ContentPreview   *string                   `json:"content_preview"`
	InputTokens      int64                     `json:"input_tokens" db:",default"`
	OutputTokens     int64                     `json:"output_tokens" db:",default"`
	CacheReadTokens  int64                     `json:"cache_read_tokens" db:",default"`
	CacheWriteTokens int64                     `json:"cache_write_tokens" db:",default"`
	CostUSD          numeric.Decimal           `json:"cost_usd" db:",default"`
	RawBytes         int64                     `json:"raw_bytes" db:",default"`
	StorageDriver    string                    `json:"storage_driver" db:",default"`
	RawPayload       *db.JSON[json.RawMessage] `json:"raw_payload"`
	StorageKey       *string                   `json:"storage_key"`
	SourceOffset     int64                     `json:"source_offset" db:",default"`
	OccurredAt       time.Time                 `json:"occurred_at" db:",default"`
	CreatedAt        time.Time                 `json:"created_at"`
	UpdatedAt        time.Time                 `json:"updated_at"`
}

type AuditLog struct {
	ID             int64                   `json:"id"`
	OrganizationID int64                   `json:"organization_id"`
	ActorUserID    *int64                  `json:"actor_user_id"`
	ActorDeviceID  *int64                  `json:"actor_device_id"`
	Action         string                  `json:"action"`
	TargetType     *string                 `json:"target_type"`
	TargetID       *string                 `json:"target_id"`
	Metadata       db.JSON[map[string]any] `json:"metadata" db:",default"`
	IPAddress      *string                 `json:"ip_address"`
	CreatedAt      time.Time               `json:"created_at"`
	UpdatedAt      time.Time               `json:"updated_at"`

	ActorUser *User `json:"actor_user,omitzero" model:"belongs_to" model_fk:"actor_user_id"`
}
