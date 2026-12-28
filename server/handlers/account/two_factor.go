package account

import (
	"context"
	"encoding/base64"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

func ShowConfirmPassword(r *web.Request) *web.Response {
	if models.CurrentUser(r).Password == nil {
		inertia.Flash(r, "error", "You sign in with Google, so there is no password to confirm.")
		return web.RedirectRoute("account.show")
	}
	return inertia.Render("Auth/ConfirmPassword", inertia.Props{})
}

type ConfirmPasswordForm struct {
	Password string `json:"password"`
}

func (f *ConfirmPasswordForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Password, rule.Required))
}

func ConfirmPassword(r *web.Request) *web.Response {
	form, err := r.Validate[ConfirmPasswordForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.ConfirmPassword(r, form.Password); err != nil {
		return web.Fail(err)
	}
	return auth.RedirectIntendedRoute("account.show")
}

type setup struct {
	QRCode string `json:"qr_code"`
	Key    string `json:"key"`
}

func ShowTwoFactor(r *web.Request) *web.Response {
	pending, err := auth.PendingTwoFactorSetup(r)
	if err != nil {
		return web.Fail(err)
	}
	var started *setup
	if pending != nil {
		svg, err := pending.QRCodeSVG()
		if err != nil {
			return web.Fail(err)
		}
		started = &setup{QRCode: "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)), Key: pending.Secret()}
	}

	credentials := models.CurrentUser(r).TwoFactorCredentials()
	left := 0
	if credentials != nil {
		left = len(credentials.RecoveryCodes())
	}
	return inertia.Render("Account/TwoFactor", inertia.Props{
		"enabled":           credentials != nil,
		"setup":             started,
		"recoveryCodesLeft": left,
		// Sent only when the page asks, so opening it doesn't put the codes on screen.
		"recoveryCodes": inertia.Optional(func(context.Context) ([]string, error) {
			if credentials == nil {
				return nil, nil
			}
			return credentials.RecoveryCodes(), nil
		}),
	})
}

func EnableTwoFactor(r *web.Request) *web.Response {
	if err := auth.EnableTwoFactor(r); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("account.two-factor")
}

type ConfirmTwoFactorForm struct {
	Code string `json:"code"`
}

func (f *ConfirmTwoFactorForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Code, rule.Required))
}

func ConfirmTwoFactor(r *web.Request) *web.Response {
	form, err := r.Validate[ConfirmTwoFactorForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.ConfirmTwoFactor(r, form.Code); err != nil {
		return web.Fail(err)
	}
	record(r, "two_factor.enabled", nil)
	inertia.Flash(r, "status", "Two-factor login is on. Save your recovery codes before you leave this page.")
	return web.RedirectRoute("account.two-factor")
}

func RegenerateRecoveryCodes(r *web.Request) *web.Response {
	if err := auth.RegenerateRecoveryCodes(r); err != nil {
		return web.Fail(err)
	}
	record(r, "two_factor.recovery_codes_replaced", nil)
	inertia.Flash(r, "status", "New recovery codes created. The old ones no longer work.")
	return web.RedirectRoute("account.two-factor")
}

func DisableTwoFactor(r *web.Request) *web.Response {
	enabled := auth.HasTwoFactor(models.CurrentUser(r))
	if err := auth.DisableTwoFactor(r); err != nil {
		return web.Fail(err)
	}
	if !enabled {
		return web.RedirectRoute("account.two-factor")
	}
	record(r, "two_factor.disabled", nil)
	inertia.Flash(r, "status", "Two-factor login is off.")
	return web.RedirectRoute("account.show")
}
