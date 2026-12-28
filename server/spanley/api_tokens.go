package spanley

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// Scopes of personal API tokens. Every token can read usage and session details; conversations are opt-in.
const (
	ScopeUsage       = "usage:read"
	ScopeTranscripts = "transcripts:read"
)

// CreateAPIToken issues a token that reads org on behalf of user.
func CreateAPIToken(ctx context.Context, user *models.User, org *models.Organization, name string, options ...auth.TokenOption) (*auth.NewAccessToken, error) {
	var created *auth.NewAccessToken
	err := db.Transaction(ctx, func(tx context.Context) error {
		var err error
		if created, err = auth.CreateToken(tx, user, name, options...); err != nil {
			return err
		}
		_, err = db.Table("personal_access_tokens").WhereEq("id", created.Token.ID).Update(tx, db.Values{"organization_id": org.ID})
		return err
	})
	return created, err
}

// TokenOrganization is the organization the request's API token reads, or ErrNoOrganization once the token's
// owner has lost access to it.
func TokenOrganization(ctx context.Context) (*models.Organization, error) {
	token, user := auth.CurrentToken(ctx), models.CurrentUser(ctx)
	if token == nil || user == nil {
		return nil, ErrNoOrganization
	}
	member, err := model.Query[models.OrganizationMember]().
		WhereEq("user_id", user.ID).
		WhereEq("login_disabled", false).
		WhereRaw("organization_id = (select organization_id from personal_access_tokens where id = ?)", token.ID).
		With("organization").
		First(ctx)
	if db.IsNotFound(err) || err == nil && member.Organization == nil {
		return nil, ErrNoOrganization
	}
	if err != nil {
		return nil, err
	}
	return member.Organization, nil
}
