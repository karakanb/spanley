package bootstrap

import (
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
	"app/spanley"
)

func Options() laravel.Options {
	var proxies []string
	return laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			proxies = trustedProxies(cfg.App.URL, env.String("SPANLEY_TRUSTED_PROXIES", ""))
		},
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.TrustedProxies = proxies
			m.TrustedHeaders = []string{"X-Forwarded-For", "X-Forwarded-Proto"}
			m.Web.Append(auth.Session[models.User]{})
			m.Tokens = true
			m.TokenPrefix = "spanley_pat_"

			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

// trustedProxies says whose word to take for a visitor's address and whether they used HTTPS. The server never
// terminates TLS itself, so with an https APP_URL a proxy is always in front of it. Without this, redirects point at
// http:// and browsers refuse to follow them from an https page, which breaks signing in and every form.
func trustedProxies(appURL, list string) []string {
	if strings.TrimSpace(list) != "" {
		var proxies []string
		for proxy := range strings.SplitSeq(list, ",") {
			if proxy = strings.TrimSpace(proxy); proxy != "" {
				proxies = append(proxies, proxy)
			}
		}
		return proxies
	}
	if strings.HasPrefix(strings.ToLower(appURL), "https://") {
		return []string{"*"}
	}
	return nil
}

func share(r *web.Request) (inertia.Props, error) {
	svc := services.From(r)
	props := inertia.Props{
		"appName":     config.From(r).App.Name,
		"multiTenant": svc.MultiTenant,
		"status":      r.Session().Get("status"),
	}

	if user := models.CurrentUser(r); user != nil {
		org, member, _ := spanley.ActiveOrganization(r, user)
		orgs, _ := spanley.UserOrganizations(r, user.ID)
		role := ""
		if member != nil {
			role = member.Role
		}
		props["auth"] = map[string]any{
			"user":          user,
			"organization":  org,
			"role":          role,
			"organizations": orgs,
		}
	} else {
		props["auth"] = map[string]any{
			"user":          nil,
			"organization":  nil,
			"role":          "",
			"organizations": []any{},
		}
	}

	return props, nil
}
