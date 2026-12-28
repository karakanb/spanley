package feature_test

import (
	"fmt"
	"net/url"
	"testing"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/spanley"
)

// memberWithPassword creates someone in an organization who signs in with "secret-password".
func memberWithPassword(t *testing.T, with ...laraveltest.Option) (*laraveltest.Client, *models.Organization, models.User) {
	t.Helper()
	client, org, _ := setupIngest(t, with...)
	password, err := hash.Make(client.Context(), "secret-password")
	if err != nil {
		t.Fatal(err)
	}
	user := client.Create(factories.User.State(func(_ *factory.Faker, u *models.User) { u.Password = &password }))
	if _, err := spanley.AddMemberToOrganization(client.Context(), org, &user, models.RoleMember, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	return client, org, user
}

func login(user models.User) url.Values {
	return url.Values{"email": {user.Email}, "password": {"secret-password"}, "remember": {"true"}}
}

func TestSigningOutLeavesOtherDevicesSignedIn(t *testing.T) {
	laptop, _, user := memberWithPassword(t)
	phone := laptop.NewBrowser()
	laptop.Post("/login", login(user)).AssertRedirect("/dashboard")
	phone.Post("/login", login(user)).AssertRedirect("/dashboard")
	laptop.Refresh(&user)
	remembered := user.AuthRememberToken()
	laptop.Post("/logout", nil).AssertRedirect("/login").AssertGuest()
	laptop.Get("/dashboard").AssertRedirect("/login")
	phone.Get("/account").AssertOK()
	laptop.Refresh(&user)
	if remembered == "" || user.AuthRememberToken() != remembered {
		t.Fatal("signing out replaced the token that keeps other devices signed in")
	}
}

func TestChangingThePasswordNeedsTheCurrentOne(t *testing.T) {
	client, _, user := memberWithPassword(t)
	form := func(current string) url.Values {
		return url.Values{"current_password": {current}, "password": {"a-new-password"}, "password_confirmation": {"a-new-password"}}
	}
	client.ActingAs(&user).Put("/account/password", form("wrong")).AssertInvalid("current_password")
	client.ActingAs(&user).Put("/account/password", form("secret-password")).AssertValid()
	client.AssertDatabaseHas("audit_logs", db.Values{"action": "account.password_changed", "actor_user_id": user.ID})
	client.Post("/logout", nil)
	client.Post("/login", login(user)).AssertInvalid("email")
	client.Post("/login", url.Values{"email": {user.Email}, "password": {"a-new-password"}}).AssertRedirect("/dashboard")
}

func TestSigningOutOtherDevices(t *testing.T) {
	// Deployments keep sessions in the database, which is what lets one browser end the others.
	laptop, org, user := memberWithPassword(t, laraveltest.Env(map[string]string{"SESSION_DRIVER": "database"}))
	phone := laptop.NewBrowser()
	laptop.Post("/login", login(user))
	phone.Post("/login", login(user))
	laptop.Post("/account/other-devices/sign-out", url.Values{"password": {"wrong"}}).AssertInvalid("password")
	phone.Get("/account").AssertOK()
	laptop.Post("/account/other-devices/sign-out", url.Values{"password": {"secret-password"}}).AssertValid()
	laptop.Get("/account").AssertInertia("Account/Index").AssertProp("hasPassword", true)
	phone.Get("/account").AssertRedirect("/login")

	// Someone who signs in with Google has no password to type.
	provider, id := social.Google, "google-id"
	google := laptop.Create(factories.User.State(func(_ *factory.Faker, u *models.User) {
		u.Password, u.Provider, u.ProviderID = nil, &provider, &id
	}))
	if _, err := spanley.AddMemberToOrganization(laptop.Context(), org, &google, models.RoleMember, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	profile := &social.Profile{ID: id, Email: google.Email, EmailVerified: true}
	laptop, phone = laptop.NewBrowser().FakeSocial(social.Google, profile), laptop.NewBrowser().FakeSocial(social.Google, profile)
	laptop.Get("/auth/google/callback").AssertRedirect("/dashboard")
	phone.Get("/auth/google/callback").AssertRedirect("/dashboard")
	laptop.Post("/account/other-devices/sign-out", nil).AssertValid()
	laptop.Get("/account").AssertInertia("Account/Index").AssertProp("hasPassword", false)
	phone.Get("/account").AssertRedirect("/login")
	laptop.Get("/account/two-factor").AssertRedirect("/confirm-password")
	laptop.Get("/confirm-password").AssertRedirect("/account")
}

func TestTwoFactorLogin(t *testing.T) {
	client, _, user := memberWithPassword(t)
	client.Post("/login", login(user))
	client.Post("/account/two-factor", nil).AssertRedirect("/confirm-password")
	client.Post("/confirm-password", url.Values{"password": {"wrong"}}).AssertInvalid("password")
	client.Post("/confirm-password", url.Values{"password": {"secret-password"}}).AssertValid()

	setup := client.Post("/account/two-factor", nil)
	client.Get("/account/two-factor").AssertInertia("Account/TwoFactor").AssertProp("enabled", false)
	client.Refresh(&user)
	if auth.HasTwoFactor(&user) {
		t.Fatal("two-factor login was on before the first code was checked")
	}
	client.Post("/account/two-factor/confirm", url.Values{"code": {"000000x"}}).AssertInvalid("code")
	client.Post("/account/two-factor/confirm", url.Values{"code": {setup.TwoFactorCode()}}).AssertValid()
	page := client.Get("/account/two-factor").AssertProp("enabled", true).AssertProp("recoveryCodesLeft", 8).AssertPropMissing("recoveryCodes")
	codes := page.ReloadOnly("recoveryCodes").Prop[[]string]("recoveryCodes")
	if len(codes) != 8 {
		t.Fatalf("got %d recovery codes", len(codes))
	}

	client.Post("/logout", nil)
	client.Post("/login", login(user)).AssertRedirect("/two-factor-challenge").AssertGuest()
	client.Get("/dashboard").AssertRedirect("/login")
	client.Post("/two-factor-challenge", url.Values{"code": {"nope"}}).AssertInvalid("code").AssertGuest()
	client.Post("/two-factor-challenge", url.Values{"code": {codes[0]}}).AssertRedirect("/dashboard")
	client.Post("/logout", nil)
	client.Post("/login", login(user))
	client.Post("/two-factor-challenge", url.Values{"code": {codes[0]}}).AssertInvalid("code").AssertGuest()

	client.Command("user:reset-two-factor nobody@example.com").AssertFailed()
	client.Command("user:reset-two-factor " + user.Email).AssertSuccessful()
	client.Post("/login", login(user)).AssertRedirect("/dashboard")
}

func TestTheTwoFactorSecretIsStoredEncryptedAndNeverSent(t *testing.T) {
	client, _, user := memberWithPassword(t)
	credentials, err := auth.GenerateTwoFactorCredentials(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	encrypted := crypt.NewEncrypted(credentials)
	user.TwoFactor = &encrypted
	if _, err := db.Table("users").WhereEq("id", user.ID).Update(client.Context(), db.Values{"two_factor": encrypted}); err != nil {
		t.Fatal(err)
	}
	client.Refresh(&user)
	client.ActingAs(&user).Get("/account").AssertProp("twoFactor", true).
		AssertPropMissing("auth.user.two_factor").AssertPropMissing("auth.user.TwoFactor").AssertDontSee(credentials.RecoveryCodes()[0])
	stored, err := db.SelectOne[struct{ TwoFactor string }](client.Context(), "select two_factor from users where id = ?", user.ID)
	if err != nil || stored.TwoFactor == "" || stored.TwoFactor == fmt.Sprint(credentials) {
		t.Fatalf("stored %q, %v", stored.TwoFactor, err)
	}
}
