package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/crypt"
)

type User struct {
	ID                    int64                                       `json:"id"`
	Name                  string                                      `json:"name"`
	Email                 string                                      `json:"email"`
	EmailVerifiedAt       *time.Time                                  `json:"email_verified_at"`
	Password              *string                                     `json:"-"`
	RememberToken         *string                                     `json:"-"`
	AvatarURL             *string                                     `json:"avatar_url"`
	Provider              *social.Provider                            `json:"provider"`
	ProviderID            *string                                     `json:"-"`
	CurrentOrganizationID *int64                                      `json:"-"`
	IsSuperAdmin          bool                                        `json:"-" db:",default"`
	LastActiveAt          *time.Time                                  `json:"-"`
	TwoFactor             *crypt.Encrypted[auth.TwoFactorCredentials] `json:"-"`
	CreatedAt             time.Time                                   `json:"created_at"`
	UpdatedAt             time.Time                                   `json:"updated_at"`
}

// HasCredentials reports whether the account has any way to sign in.
func (u User) HasCredentials() bool {
	return u.Password != nil || u.ProviderID != nil
}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	if u.Password == nil {
		return ""
	}

	return *u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

func (u User) TwoFactorAccount() string {
	return u.Email
}

func (u User) TwoFactorCredentials() *auth.TwoFactorCredentials {
	if u.TwoFactor == nil {
		return nil
	}

	return &u.TwoFactor.Value
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
