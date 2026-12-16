package routes

import (
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	apihandler "app/handlers/api"
	"app/tracey"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", func(*web.Request) *web.Response {
		return web.JSON(map[string]string{
			"app":     "tracey",
			"laravel": laravel.Version,
		})
	})

	route.Prefix("/v1").Group(func(route *routing.Router) {
		route.Get("/health", apihandler.Health)

		// Single-command OAuth 2.0 Device Flow (`tracey login`)
		route.Post("/auth/device/start", apihandler.StartDeviceAuth)
		route.Post("/auth/device/poll", apihandler.PollDeviceAuth)

		// Zero-touch MDM fleet enrollment (`tracey enroll`)
		route.Post("/enroll", apihandler.Enroll)

		// Authenticated scoped device endpoints
		ingest := route.Middleware(web.MiddlewareFunc(apihandler.RawIngestBody))
		ingest.Post("/ingest/batch", apihandler.IngestBatch).
			Limits(web.Limits{Body: tracey.MaxIngestBodyBytes}).
			Timeout(2 * time.Minute)
		ingest.Post("/ingest/large", apihandler.IngestLarge).Limits(web.Limits{Body: tracey.MaxLargeBodyBytes}).Timeout(2 * time.Minute)
		route.Post("/devices/heartbeat", apihandler.Heartbeat)
		route.Get("/devices/commands", apihandler.ListCommands)
		route.Post("/devices/commands/{command}/result", apihandler.ReportCommandResult)
	})
}
