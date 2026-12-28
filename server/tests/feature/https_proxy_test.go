package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

// Browsers refuse to follow a redirect to http:// from an https page, so one of these pointing at http:// looks to
// people like a button that does nothing.
func TestRedirectsStayOnHTTPSBehindAProxy(t *testing.T) {
	const site = "https://example.com"
	for name, env := range map[string]map[string]string{
		"any proxy":   {"APP_URL": site},
		"named proxy": {"APP_URL": site, "SPANLEY_TRUSTED_PROXIES": "10.0.0.0/8, 192.0.2.0/24"},
	} {
		t.Run(name, func(t *testing.T) {
			client, _, user := memberWithPassword(t, laraveltest.Env(env))
			browser := client.WithoutRedirects().WithHeader("X-Forwarded-Proto", "https").
				WithHeader("X-Forwarded-For", "203.0.113.9").WithHeader("Origin", site).WithHeader("Referer", site+"/login")
			to := func(response *webtest.Response, path string) {
				t.Helper()
				if got := response.Header.Get("Location"); got != site+path && got != path {
					t.Errorf("redirected to %q, want %s", got, site+path)
				}
			}
			to(browser.Get("/dashboard"), "/login")
			to(browser.Post("/login", url.Values{"email": {user.Email}, "password": {"wrong"}}), "/login")
			to(browser.Post("/login", login(user)), "/dashboard")
			to(browser.WithHeader("Referer", site+"/account").Put("/account/password", url.Values{"current_password": {"wrong"}}), "/account")
			to(browser.Post("/logout", nil), "/login")
		})
	}
	t.Run("a proxy that isn't named is not believed", func(t *testing.T) {
		c, _, _ := setupIngest(t, laraveltest.Env(map[string]string{"APP_URL": site, "SPANLEY_TRUSTED_PROXIES": "10.0.0.0/8"}))
		if got := c.WithoutRedirects().WithHeader("X-Forwarded-Proto", "https").Get("/dashboard").Header.Get("Location"); got == "" || got[:5] == "https" {
			t.Errorf("redirected to %q", got)
		}
	})
}
