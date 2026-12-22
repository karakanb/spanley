package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
	RoleViewer = "viewer"
)

const (
	StorageDriverDatabase = "database"
	StorageDriverS3       = "s3"
)

type OrgSettings struct {
	DefaultSyncIntervalSeconds int      `json:"default_sync_interval_seconds"`
	RedactSecrets              bool     `json:"redact_secrets"`
	AllowRemoteCommands        bool     `json:"allow_remote_commands"`
	AllowedAgents              []string `json:"allowed_agents"`
	CustomRedactionPatterns    []string `json:"custom_redaction_patterns,omitempty"`
	AutoJoinByDomain           bool     `json:"auto_join_by_domain"`
}

func DefaultOrgSettings() OrgSettings {
	return OrgSettings{
		DefaultSyncIntervalSeconds: 15,
		RedactSecrets:              true,
		AllowRemoteCommands:        true,
		AllowedAgents:              AllAgentTypes(),
		AutoJoinByDomain:           false,
	}
}

type Organization struct {
	ID                 int64                `json:"id"`
	Name               string               `json:"name"`
	Slug               string               `json:"slug"`
	Domain             *string              `json:"domain"`
	Plan               string               `json:"plan" db:",default"`
	TraceStorageDriver string               `json:"trace_storage_driver" db:",default"`
	RetentionDays      int                  `json:"retention_days" db:",default"`
	Settings           db.JSON[OrgSettings] `json:"settings" db:",default"`
	CreatedAt          time.Time            `json:"created_at"`
	UpdatedAt          time.Time            `json:"updated_at"`
}

type OrganizationMember struct {
	ID             int64     `json:"id"`
	OrganizationID int64     `json:"organization_id"`
	UserID         int64     `json:"user_id"`
	Role           string    `json:"role" db:",default"`
	Department     *string   `json:"department"`
	Title          *string   `json:"title"`
	ExternalID     *string   `json:"external_id"`
	LoginDisabled  bool      `json:"login_disabled" db:",default"`
	JoinedAt       time.Time `json:"joined_at" db:",default"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	User         *User         `json:"user,omitzero" model:"belongs_to"`
	Organization *Organization `json:"organization,omitzero" model:"belongs_to"`
}

func (m OrganizationMember) IsAdmin() bool {
	return m.Role == RoleOwner || m.Role == RoleAdmin
}

type Team struct {
	ID             int64     `json:"id"`
	OrganizationID int64     `json:"organization_id"`
	Name           string    `json:"name"`
	Slug           string    `json:"slug"`
	Description    *string   `json:"description"`
	ExternalID     *string   `json:"external_id"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	Members []TeamMember `json:"members,omitzero" model:"has_many"`
}

type TeamMember struct {
	OrganizationID int64     `json:"organization_id"`
	ID             int64     `json:"id"`
	TeamID         int64     `json:"team_id"`
	UserID         int64     `json:"user_id"`
	Role           string    `json:"role" db:",default"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
	Team *Team `json:"team,omitzero" model:"belongs_to"`
}

type OrganizationInvitation struct {
	VerificationHash      *string    `json:"-"`
	VerificationExpiresAt *time.Time `json:"-"`
	ID                    int64      `json:"id"`
	OrganizationID        int64      `json:"organization_id"`
	TeamID                *int64     `json:"team_id"`
	InvitedByUserID       *int64     `json:"invited_by_user_id"`
	Email                 string     `json:"email"`
	Role                  string     `json:"role" db:",default"`
	Token                 string     `json:"token"`
	ExpiresAt             time.Time  `json:"expires_at"`
	AcceptedAt            *time.Time `json:"accepted_at"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`

	Organization *Organization `json:"organization,omitzero" model:"belongs_to"`
	Team         *Team         `json:"team,omitzero" model:"belongs_to"`
}

type GoogleSyncSummary struct {
	UsersImported  int      `json:"users_imported"`
	UsersUpdated   int      `json:"users_updated"`
	GroupsImported int      `json:"groups_imported"`
	GroupsUpdated  int      `json:"groups_updated"`
	Mode           string   `json:"mode"`
	Warnings       []string `json:"warnings,omitempty"`
}

type GoogleWorkspaceConnection struct {
	ID                          int64                       `json:"id"`
	OrganizationID              int64                       `json:"organization_id"`
	Domain                      string                      `json:"domain"`
	ClientID                    *string                     `json:"client_id"`
	ClientSecretEncrypted       *string                     `json:"-"`
	ServiceAccountJSONEncrypted *string                     `json:"-"`
	AdminEmail                  *string                     `json:"admin_email"`
	AutoProvisionUsers          bool                        `json:"auto_provision_users"`
	AutoSyncGroups              bool                        `json:"auto_sync_groups"`
	DefaultRole                 string                      `json:"default_role" db:",default"`
	SyncStatus                  string                      `json:"sync_status" db:",default"`
	LastSyncedAt                *time.Time                  `json:"last_synced_at"`
	LastSyncSummary             *db.JSON[GoogleSyncSummary] `json:"last_sync_summary"`
	LastError                   *string                     `json:"last_error"`
	CreatedAt                   time.Time                   `json:"created_at"`
	UpdatedAt                   time.Time                   `json:"updated_at"`
}

func ManageOrganization(orgID int64) auth.Ability[User] {
	return func(ctx context.Context, user *User) error {
		if user.IsSuperAdmin {
			return nil
		}
		member, err := model.Query[OrganizationMember]().
			WhereEq("organization_id", orgID).
			WhereEq("user_id", user.ID).
			WhereEq("login_disabled", false).
			First(ctx)
		if err != nil {
			return auth.Deny("You do not belong to this organization.")
		}
		return auth.Allow(member.IsAdmin())
	}
}

func AccessOrganization(orgID int64) auth.Ability[User] {
	return func(ctx context.Context, user *User) error {
		if user.IsSuperAdmin {
			return nil
		}
		exists, err := model.Query[OrganizationMember]().
			WhereEq("organization_id", orgID).
			WhereEq("user_id", user.ID).
			WhereEq("login_disabled", false).
			Exists(ctx)
		if err != nil {
			return err
		}
		return auth.Allow(exists)
	}
}
