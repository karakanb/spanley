// Package account lets people manage their own sign-in: password, two-factor codes, devices and API tokens.
package account

import (
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/str"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/spanley"
)

type token struct {
	ID           int64             `json:"id"`
	Name         string            `json:"name"`
	Scopes       db.JSON[[]string] `json:"scopes"`
	Organization string            `json:"organization"`
	CreatedAt    time.Time         `json:"created_at"`
	LastUsedAt   *time.Time        `json:"last_used_at"`
	ExpiresAt    *time.Time        `json:"expires_at"`
}

func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	tokens, err := db.Select[token](r, `
		select t.id, t.name, t.scopes, coalesce(o.name, '') as organization, t.created_at, t.last_used_at, t.expires_at
		from personal_access_tokens t left join organizations o on o.id = t.organization_id
		where t.user_id = ? order by t.id desc`, user.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Account/Index", inertia.Props{
		"hasPassword": user.Password != nil,
		"twoFactor":   auth.HasTwoFactor(user),
		"tokens":      tokens,
		"apiURL":      services.From(r).AppURL + "/api/v1",
	})
}

type UpdatePasswordForm struct {
	CurrentPassword      string `json:"current_password"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func (f *UpdatePasswordForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.CurrentPassword, rule.Required, auth.CurrentPassword),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password, rule.Confirmed),
	)
}

func UpdatePassword(r *web.Request) *web.Response {
	form, err := r.Validate[UpdatePasswordForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.UpdatePassword(r, form.Password); err != nil {
		return web.Fail(err)
	}
	record(r, "account.password_changed", nil)
	inertia.Flash(r, "status", "Password changed. Your other devices are signed out.")
	return web.Back()
}

type SignOutForm struct {
	Password string `json:"password"`
}

func SignOutOtherDevices(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	form, err := r.Bind[SignOutForm]()
	if err != nil {
		return web.Fail(err)
	}
	if user.Password != nil {
		err = auth.LogoutOtherDevices(r, form.Password)
	} else {
		err = signOutOthersWithoutPassword(r, user)
	}
	if err != nil {
		return web.Fail(err)
	}
	record(r, "account.other_devices_signed_out", nil)
	inertia.Flash(r, "status", "Your other devices are signed out.")
	return web.Back()
}

// People who only sign in with Google have no password for the framework to check and rehash, so replace
// what their other browsers hold: the remember token and the stored sessions.
func signOutOthersWithoutPassword(r *web.Request, user *models.User) error {
	remember := str.Random(60)
	if _, err := db.Table("users").WhereEq("id", user.ID).Update(r, db.Values{"remember_token": remember}); err != nil {
		return err
	}
	user.RememberToken = &remember
	if err := auth.Login(r, user, true); err != nil {
		return err
	}
	r.Session().DestroyOtherSessions(user.AuthIdentifier())
	return nil
}

type CreateTokenForm struct {
	Name        string `json:"name"`
	Transcripts bool   `json:"transcripts"`
	ExpiresDays int    `json:"expires_days"`
}

func (f *CreateTokenForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.ExpiresDays, rule.In(0, 30, 90, 365)),
	)
}

func CreateToken(r *web.Request) *web.Response {
	form, err := r.Validate[CreateTokenForm]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	scopes := []string{spanley.ScopeUsage}
	if form.Transcripts {
		scopes = append(scopes, spanley.ScopeTranscripts)
	}
	options := []auth.TokenOption{auth.WithScopes(scopes...)}
	if form.ExpiresDays > 0 {
		options = append(options, auth.ExpiresIn(time.Duration(form.ExpiresDays)*24*time.Hour))
	}
	created, err := spanley.CreateAPIToken(r, user, org, form.Name, options...)
	if err != nil {
		return web.Fail(err)
	}
	record(r, "api_token.created", map[string]any{"token_id": created.Token.ID, "name": form.Name, "scopes": scopes, "expires_days": form.ExpiresDays})
	inertia.Flash(r, "api_token", created.PlainText())
	return web.Back()
}

func RevokeToken(r *web.Request) *web.Response {
	id, err := r.PathInt("token")
	if err != nil {
		return web.Fail(err)
	}
	found, err := auth.FindToken(r, models.CurrentUser(r), id)
	if err != nil {
		return web.Fail(err)
	}
	if found == nil {
		return web.Abort(http.StatusNotFound)
	}
	if err := found.Revoke(r); err != nil {
		return web.Fail(err)
	}
	record(r, "api_token.revoked", map[string]any{"token_id": id, "name": found.Name})
	inertia.Flash(r, "status", "API token revoked.")
	return web.Back()
}

// record adds the action to the audit log of the organization the person is working in.
func record(r *web.Request, action string, metadata map[string]any) {
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return
	}
	spanley.RecordAudit(r, org.ID, &user.ID, nil, action, "user", strconv.FormatInt(user.ID, 10), metadata, r.IP())
}
