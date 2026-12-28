package bootstrap

import (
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
	return laravel.Options{
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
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
