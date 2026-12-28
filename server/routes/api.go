package routes

import (
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	apihandler "app/handlers/api"
	"app/spanley"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", func(*web.Request) *web.Response {
		return web.JSON(map[string]string{
			"app":     "spanley",
			"laravel": laravel.Version,
		})
	})

	route.Prefix("/v1").Group(func(route *routing.Router) {
		route.Get("/health", apihandler.Health)

		// Single-command OAuth 2.0 Device Flow (`spanley login`)
		route.Post("/auth/device/start", apihandler.StartDeviceAuth)
		route.Post("/auth/device/poll", apihandler.PollDeviceAuth)

		// Zero-touch MDM fleet enrollment (`spanley enroll`)
		route.Post("/enroll", apihandler.Enroll)

		// Authenticated scoped device endpoints
		ingest := route.Middleware(web.MiddlewareFunc(apihandler.RawIngestBody))
		ingest.Post("/ingest/batch", apihandler.IngestBatch).
			Limits(web.Limits{Body: spanley.MaxIngestBodyBytes}).
			Timeout(2 * time.Minute)
		ingest.Post("/ingest/large", apihandler.IngestLarge).Limits(web.Limits{Body: spanley.MaxLargeBodyBytes}).Timeout(2 * time.Minute)
		route.Post("/devices/heartbeat", apihandler.Heartbeat)
		route.Get("/devices/commands", apihandler.ListCommands)
		route.Post("/devices/commands/{command}/result", apihandler.ReportCommandResult)

		// Read-only access for people's own scripts and BI tools, with personal API tokens
		route.Middleware(auth.Authenticate{}, middleware.ThrottlePerMinute(120), auth.RequireScopes(spanley.ScopeUsage)).Group(func(route *routing.Router) {
			route.Get("/me", apihandler.Me)
			route.Get("/usage", apihandler.Usage)
			route.Get("/sessions", apihandler.ListSessions)
			route.Get("/sessions/{session}", apihandler.ShowSession)
			route.Get("/sessions/{session}/events", apihandler.ListSessionEvents).Middleware(auth.RequireScopes(spanley.ScopeTranscripts))
		})
	})
}
