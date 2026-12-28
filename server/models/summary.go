package models

import (
	"time"

	"go.laravel.com/crypt"
)

const (
	SummaryAnthropic = "anthropic"
	SummaryOpenAI    = "openai"
	SummaryGemini    = "gemini"
	SummaryOllama    = "ollama"
)

const (
	OutcomeCompleted = "completed"
	OutcomePartial   = "partial"
	OutcomeFailed    = "failed"
	OutcomeUnclear   = "unclear"
)

// SummarySettings is an organization's choice to have an AI provider summarize its sessions.
type SummarySettings struct {
	ID             int64                    `json:"-"`
	OrganizationID int64                    `json:"-"`
	Enabled        bool                     `json:"enabled"`
	Provider       string                   `json:"provider"`
	Model          *string                  `json:"model"`
	APIKey         *crypt.Encrypted[string] `json:"-"`
	DailyLimit     int                      `json:"daily_limit"`
	BackfillDays   int                      `json:"backfill_days"`
	EnabledAt      *time.Time               `json:"enabled_at"`
	UsedOn         *time.Time               `json:"-"`
	UsedToday      int                      `json:"-"`
	LastError      *string                  `json:"last_error"`
	LastErrorAt    *time.Time               `json:"last_error_at"`
	CreatedAt      time.Time                `json:"-"`
	UpdatedAt      time.Time                `json:"-"`
}

func (SummarySettings) TableName() string { return "summary_settings" }
