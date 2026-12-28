package authhandler

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/spanley"
)

func ShowLogin(r *web.Request) *web.Response {
	svc := services.From(r)
	hasOrg, err := model.Query[models.Organization]().Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Auth/Login", inertia.Props{
		"canRegister":   !hasOrg,
		"googleEnabled": svc.GoogleOAuthEnabled,
		"multiTenant":   svc.MultiTenant,
	})
}

type LoginForm struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (f *LoginForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

func Login(r *web.Request) *web.Response {
	form, err := r.Validate[LoginForm]()
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.AttemptThrottled(r, form.Email, form.Password, form.Remember, rate.PerMinute(10)); err != nil {
		return web.Fail(err)
	}

	return signedIn(r)
}

func signedIn(r *web.Request) *web.Response {
	if user := models.CurrentUser(r); user != nil {
		_, _ = db.Table("users").WhereEq("id", user.ID).Update(r, db.Values{
			"last_active_at": time.Now().UTC(),
		})
	}

	return auth.RedirectIntendedRoute("dashboard")
}

func ShowTwoFactorChallenge(r *web.Request) *web.Response {
	user, err := auth.ChallengedUser[models.User](r)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		return web.RedirectRoute("login")
	}

	return inertia.Render("Auth/TwoFactorChallenge", inertia.Props{})
}

type TwoFactorChallengeForm struct {
	Code string `json:"code"`
}

func (f *TwoFactorChallengeForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Code, rule.Required))
}

func TwoFactorChallenge(r *web.Request) *web.Response {
	form, err := r.Validate[TwoFactorChallengeForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.CompleteTwoFactorChallenge(r, form.Code); err != nil {
		return web.Fail(err)
	}

	return signedIn(r)
}

func ShowRegister(r *web.Request) *web.Response {
	svc := services.From(r)
	hasOrg, err := model.Query[models.Organization]().Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if hasOrg {
		return web.Redirect("/login")
	}
	return inertia.Render("Auth/Register", inertia.Props{
		"googleEnabled": svc.GoogleOAuthEnabled,
		"multiTenant":   svc.MultiTenant,
		"needsOrgName":  true,
		"requireToken":  svc.BootstrapToken != "",
	})
}

type RegisterForm struct {
	BootstrapToken       string `json:"bootstrap_token"`
	Name                 string `json:"name"`
	Email                string `json:"email" transform:"lowercase"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
	OrganizationName     string `json:"organization_name"`
}

func (f *RegisterForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Email, rule.Required, rule.Email, model.Unique[models.User]()),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password, rule.Confirmed),
		rule.Field(&f.OrganizationName, rule.Max(120)),
	)
}

func Register(r *web.Request) *web.Response {
	// Reject closed signups before validation or password hashing. Check again
	// under the setup lock below to serialize concurrent first registrations.
	if exists, err := model.Query[models.Organization]().Exists(r); err != nil {
		return web.Fail(err)
	} else if exists {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Validate[RegisterForm]()
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	if svc.BootstrapToken != "" && subtle.ConstantTimeCompare([]byte(form.BootstrapToken), []byte(svc.BootstrapToken)) != 1 {
		return web.Invalid("bootstrap_token", "A valid server setup token is required.")
	}
	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}
	now := time.Now().UTC()
	user := models.User{Name: form.Name, Email: form.Email, Password: &hashed, LastActiveAt: &now}
	var org *models.Organization
	closed := errors.New("registration closed")
	err = db.Transaction(r, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, "lock table organizations in share row exclusive mode"); err != nil {
			return err
		}
		exists, err := model.Query[models.Organization]().Exists(ctx)
		if err != nil {
			return err
		}
		if exists {
			return closed
		}
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
		org, err = spanley.CreateOrganizationForUser(ctx, &user, form.OrganizationName, nil)
		return err
	})
	if errors.Is(err, closed) {
		return web.Abort(http.StatusForbidden)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, &user, true); err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "user.registered", "user", user.AuthIdentifier(), map[string]any{
		"email": user.Email,
	}, r.IP())

	return web.RedirectRoute("dashboard")
}

func Logout(r *web.Request) *web.Response {
	if err := auth.LogoutCurrentDevice(r); err != nil {
		return web.Fail(err)
	}
	inertia.ClearHistory(r)
	return web.Redirect("/login")
}

func SocialRedirect(r *web.Request) *web.Response {
	return social.Redirect(r, social.Provider(r.PathValue("provider")))
}

func SocialCallback(r *web.Request) *web.Response {
	provider := social.Provider(r.PathValue("provider"))
	profile, err := social.User(r, provider)
	if err != nil {
		return web.Fail(err)
	}

	user, err := findOrCreateSocialUser(r, profile)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		inertia.Flash(r, "error", "Google sign-in is unavailable for this account. Sign in with your password or ask your administrator for an invitation.")
		return web.Redirect("/login")
	}

	if err := auth.LoginWithTwoFactor(r, user, true); err != nil {
		return web.Fail(err)
	}
	return auth.RedirectIntendedRoute("dashboard")
}

func findOrCreateSocialUser(ctx context.Context, profile *social.Profile) (*models.User, error) {
	email := strings.ToLower(strings.TrimSpace(profile.Email))
	if profile.Provider != social.Google || profile.ID == "" || email == "" || !profile.EmailVerified {
		return nil, nil
	}
	linked, err := model.Query[models.User]().WhereEq("provider", profile.Provider).WhereEq("provider_id", profile.ID).First(ctx)
	if err == nil {
		if !strings.EqualFold(linked.Email, email) {
			return nil, nil
		}
		return &linked, nil
	}
	if !db.IsNotFound(err) {
		return nil, err
	}
	// Automatic provisioning requires a managed Google Workspace identity.
	_, domain, ok := strings.Cut(email, "@")
	hosted, _ := profile.Raw["hd"].(string)
	if !ok || !strings.EqualFold(hosted, domain) {
		return nil, nil
	}
	existing, err := model.Query[models.User]().WhereEq("email", email).First(ctx)
	if err == nil {
		// Only directory-provisioned accounts can be linked at first Google sign-in.
		if existing.Password != nil || existing.ProviderID != nil {
			return nil, nil
		}
		// Members added without a login need an invitation before they can sign in.
		memberships, err := model.Query[models.OrganizationMember]().WhereEq("user_id", existing.ID).Get(ctx)
		if err != nil {
			return nil, err
		}
		if len(memberships) > 0 && !slices.ContainsFunc(memberships, func(m models.OrganizationMember) bool { return !m.LoginDisabled }) {
			return nil, nil
		}
		now := time.Now().UTC()
		n, err := db.Table("users").WhereEq("id", existing.ID).WhereNull("provider_id").WhereNull("password").Update(ctx, db.Values{
			"provider": profile.Provider, "provider_id": profile.ID, "email_verified_at": now, "avatar_url": nullIfEmpty(profile.Avatar), "last_active_at": now})
		if err != nil || n != 1 {
			return nil, err
		}
		existing.EmailVerifiedAt = &now
		return &existing, nil
	}
	if !db.IsNotFound(err) {
		return nil, err
	}
	orgID := services.From(ctx).VerifiedDomains[domain]
	if orgID == 0 {
		return nil, nil
	}
	org, err := model.Query[models.Organization]().WhereEq("id", orgID).WhereEq("domain", domain).First(ctx)
	if db.IsNotFound(err) || (err == nil && !org.Settings.V.AutoJoinByDomain) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	p := profile.Provider
	pid := profile.ID
	user := models.User{
		Name:            cmp.Or(profile.Name, email),
		Email:           email,
		EmailVerifiedAt: &now,
		AvatarURL:       nullIfEmpty(profile.Avatar),
		Provider:        &p,
		ProviderID:      &pid,
		LastActiveAt:    &now,
	}
	err = db.Transaction(ctx, func(tx context.Context) error {
		if err := model.Create(tx, &user); err != nil {
			return err
		}
		_, err := spanley.AddMemberToOrganization(tx, &org, &user, models.RoleMember, nil, nil, nil)
		return err
	})
	return &user, err
}

func nullIfEmpty(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}
