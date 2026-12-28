package routes

import (
	"net/http"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/account"
	"app/handlers/analytics"
	authhandler "app/handlers/auth"
	"app/handlers/dashboard"
	"app/handlers/devices"
	"app/handlers/sessionevents"
	"app/handlers/sessions"
	"app/handlers/settings"
	"app/handlers/team"
	"app/models"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", func(r *web.Request) *web.Response {
		if models.CurrentUser(r) != nil {
			return web.RedirectRoute("dashboard")
		}
		if hasOrg, err := model.Query[models.Organization]().Exists(r); err == nil && !hasOrg {
			return web.RedirectRoute("register")
		}
		return web.RedirectRoute("login")
	})

	// Public invitation acceptance links (works for both new & existing users).
	route.Get("/invitations/{token}", team.ShowInvite).Name("invitations.show")
	route.Post("/invitations/{token}/code", team.SendCode)
	route.Post("/invitations/{token}/accept", team.AcceptInvite).Name("invitations.accept")

	// Guest-only auth routes.
	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", authhandler.ShowLogin).Name("login")
		route.Post("/login", authhandler.Login)
		route.Get("/two-factor-challenge", authhandler.ShowTwoFactorChallenge).Name("two-factor.challenge")
		route.Post("/two-factor-challenge", authhandler.TwoFactorChallenge)
		route.Get("/register", authhandler.ShowRegister).Name("register")
		route.Post("/register", authhandler.Register)
		route.Get("/auth/{provider}/redirect", authhandler.SocialRedirect)
		route.Get("/auth/{provider}/callback", authhandler.SocialCallback)
	})

	// Authenticated application routes.
	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Post("/logout", authhandler.Logout).Name("logout")

		route.Get("/confirm-password", account.ShowConfirmPassword).Name("password.confirm")
		route.Post("/confirm-password", account.ConfirmPassword).Middleware(middleware.ThrottlePerMinute(10))

		// The signed-in person's own account
		route.Get("/account", account.Show).Name("account.show")
		route.Put("/account/password", account.UpdatePassword).Middleware(middleware.ThrottlePerMinute(10)).Name("account.password")
		route.Post("/account/other-devices/sign-out", account.SignOutOtherDevices).Middleware(middleware.ThrottlePerMinute(10)).Name("account.other-devices")
		route.Post("/account/tokens", account.CreateToken).Name("account.tokens.store")
		route.Delete("/account/tokens/{token}", account.RevokeToken).Name("account.tokens.destroy")
		route.Middleware(auth.RequirePassword{}).Group(func(route *routing.Router) {
			route.Get("/account/two-factor", account.ShowTwoFactor).Name("account.two-factor")
			route.Post("/account/two-factor", account.EnableTwoFactor)
			route.Post("/account/two-factor/confirm", account.ConfirmTwoFactor)
			route.Post("/account/two-factor/recovery-codes", account.RegenerateRecoveryCodes)
			route.Delete("/account/two-factor", account.DisableTwoFactor)
		})

		route.Get("/dashboard", dashboard.Index).Name("dashboard")

		// Sessions & Traces
		route.Get("/sessions", sessions.Index).Name("sessions.index")
		route.Get("/sessions/export", sessions.BulkExport).Name("sessions.bulk-export")
		route.Get("/sessions/{session}", sessions.Show).Name("sessions.show")
		route.Get("/sessions/{session}/export", sessions.Export).Name("sessions.export")
		route.Get("/sessions/{session}/events", sessionevents.Index).Name("sessions.events.index")
		route.Get("/sessions/{session}/events/{event}", sessionevents.Show).Name("sessions.events.show")
		route.Delete("/sessions/{session}", sessions.Destroy).Name("sessions.destroy")
		route.Post("/sessions/{session}/summary", sessions.Summarize).Timeout(2 * time.Minute).Name("sessions.summary")

		// Analytics
		route.Get("/analytics", analytics.Index).Name("analytics.index")
		route.Get("/analytics/export", analytics.Export).Name("analytics.export")

		// Devices, Fleet Rollout & OAuth Device Authorization
		route.Get("/devices", devices.Index).Name("devices.index")
		route.Patch("/devices/{device}", devices.Update).Name("devices.update")
		route.Patch("/devices/{device}/owner", devices.Assign).Name("devices.assign")
		route.Delete("/devices/{device}", devices.Destroy).Name("devices.destroy")
		route.Post("/devices/{device}/commands", devices.IssueCommand).Name("devices.commands")
		route.Post("/enrollment-tokens", devices.CreateEnrollmentToken).Name("enrollment-tokens.store")
		route.Delete("/enrollment-tokens/{token}", devices.RevokeEnrollmentToken).Name("enrollment-tokens.destroy")
		route.Get("/device", devices.ShowDeviceAuth).Name("device.authorize")
		route.Post("/device", devices.ApproveDeviceAuth).Name("device.approve")

		// Team, Members & Invitations
		route.Get("/team", team.Index).Name("team.index")
		route.Post("/team/invitations", team.StoreInvite).Name("team.invitations.store")
		route.Delete("/team/invitations/{invitation}", team.RevokeInvite).Name("team.invitations.destroy")
		route.Post("/team/members", team.StoreMember).Name("team.members.store")
		route.Patch("/team/members/{member}", team.UpdateMember).Name("team.members.update")
		route.Delete("/team/members/{member}", team.RemoveMember).Name("team.members.destroy")
		route.Post("/team/groups", team.CreateTeam).Name("team.groups.store")
		route.Delete("/team/groups/{team}", team.DeleteTeam).Name("team.groups.destroy")
		route.Post("/team/groups/{team}/members", team.AddTeamMember).Name("team.groups.members.store")
		route.Delete("/team/groups/{team}/members/{user}", team.RemoveTeamMember).Name("team.groups.members.destroy")

		// Settings, Storage, Google Workspace & Multi-Tenant Org Switcher
		route.Get("/settings", settings.Index).Name("settings.index")
		route.Patch("/settings/general", settings.UpdateGeneral).Name("settings.general")
		route.Patch("/settings/storage", settings.UpdateStorage).Name("settings.storage")
		route.Put("/settings/summaries", settings.UpdateSummaries).Timeout(time.Minute).Name("settings.summaries")
		route.Post("/settings/storage/migrate-s3", settings.MigrateToS3).Name("settings.storage.migrate")
		route.Post("/settings/google-workspace", settings.SaveGoogleWorkspace).Name("settings.google.save")
		route.Post("/settings/google-workspace/sync", settings.SyncGoogleWorkspace).Timeout(5 * time.Minute).Name("settings.google.sync")
		route.Post("/organizations/switch", settings.SwitchOrganization).Name("organizations.switch")
		route.Post("/organizations", settings.CreateOrganization).Name("organizations.store")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
