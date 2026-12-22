package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/spanley"
)

func TestMemberWithoutLoginGetsAccessOnlyThroughAnInvitation(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	owner, _ := model.Find[models.User](ctx, *dev.UserID)
	viewer := client.Create(factories.User)
	if _, err := spanley.AddMemberToOrganization(ctx, org, &viewer, models.RoleViewer, nil, nil, nil); err != nil {
		t.Fatal(err)
	}

	form := url.Values{"name": {"Ada"}, "email": {"Ada@Example.com"}}
	client.ActingAs(&viewer).Post("/team/members", form).AssertStatus(403)
	client.ActingAs(&owner).Post("/team/members", form).AssertOK()
	ada, err := model.Query[models.User]().WhereEq("email", "ada@example.com").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("organization_members", db.Values{"user_id": ada.ID, "organization_id": org.ID, "role": "member", "login_disabled": true})
	client.ActingAs(&owner).Post("/team/members", form)
	client.AssertDatabaseCount("organization_members", 3)

	// No route into the workspace: not an existing session, a role change or Google.
	client.ActingAs(&ada).Get("/dashboard").AssertInertia("Auth/NoOrganization")
	client.ActingAs(&ada).Post("/organizations/switch", url.Values{"organization_id": {fmt.Sprint(org.ID)}}).AssertStatus(403)
	member, err := model.Query[models.OrganizationMember]().WhereEq("user_id", ada.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&owner).PatchJSON(fmt.Sprintf("/team/members/%d", member.ID), map[string]string{"role": "admin"}).AssertStatus(422)
	profile := &social.Profile{ID: "ada", Name: "Ada", Email: "ada@example.com", EmailVerified: true, Raw: map[string]any{"hd": "example.com"}}
	client.FakeSocial(social.Google, profile).Get("/auth/google/callback").AssertRedirect("/login")

	client.ActingAs(&owner).Post("/team/invitations", url.Values{"emails": {ada.Email}, "role": {"admin"}}).AssertOK()
	inv, err := model.Query[models.OrganizationInvitation]().WhereEq("email", ada.Email).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	services.From(ctx).MailConfigured = true
	path := "/invitations/" + inv.Token
	accept := url.Values{"name": {"Ada L"}, "password": {"securepass123"}, "code": {"wrong"}}
	client.Post(path+"/accept", accept)
	client.AssertDatabaseHas("organization_members", db.Values{"user_id": ada.ID, "login_disabled": true})

	emails := mailtest.New(client)
	client.Post(path+"/code", url.Values{}).AssertOK()
	_, code, _ := strings.Cut(emails.Emails()[0].Text, "\n\n")
	accept.Set("code", strings.TrimSpace(code))
	client.Post(path+"/accept", accept).AssertRedirect("/dashboard")
	client.AssertDatabaseHas("organization_members", db.Values{"user_id": ada.ID, "organization_id": org.ID, "role": "admin", "login_disabled": false})
	client.AssertDatabaseCount("users", 3)
	saved, err := model.Find[models.User](ctx, ada.ID)
	if err != nil || saved.Password == nil || saved.Name != "Ada L" {
		t.Fatal("expected the existing account to gain a password")
	}
	client.ActingAs(&saved).Get("/team").AssertOK()
}

func TestInviteLinkAloneAdmitsNewAdminWhenEmailIsNotConfigured(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	owner, _ := model.Find[models.User](ctx, *dev.UserID)
	client.ActingAs(&owner).Post("/team/invitations", url.Values{"emails": {"new@example.com"}, "role": {"admin"}}).AssertOK()
	inv, err := model.Query[models.OrganizationInvitation]().WhereEq("email", "new@example.com").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	path := "/invitations/" + inv.Token + "/accept"
	form := url.Values{"name": {"New Admin"}, "password": {"securepass123"}}

	// Organizations sharing a server still need proof of mailbox ownership.
	services.From(ctx).MultiTenant = true
	client.Post(path, form)
	client.AssertDatabaseCount("users", 1)
	services.From(ctx).MultiTenant = false

	client.Post(path, form).AssertRedirect("/dashboard")
	client.AssertDatabaseHas("users", db.Values{"email": "new@example.com", "email_verified_at": nil})
	client.AssertDatabaseHas("organization_members", db.Values{"organization_id": org.ID, "role": "admin"})
	client.Post(path, form).AssertStatus(410)
}

func TestAssigningADeviceCreditsItsSessions(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	owner, _ := model.Find[models.User](ctx, *dev.UserID)
	unlinked := client.Create(factories.Device, func(d *models.Device) { d.OrganizationID = org.ID })
	ingest(t, client, org, unlinked, exampleSession())
	client.AssertDatabaseHas("trace_sessions", db.Values{"device_id": unlinked.ID, "user_id": nil})

	team := models.Team{OrganizationID: org.ID, Name: "Core", Slug: "core"}
	if err := model.Create(ctx, &team); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&owner).Post("/team/members", url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "team_id": {fmt.Sprint(team.ID)}}).AssertOK()
	ada, err := model.Query[models.User]().WhereEq("email", "ada@example.com").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/devices/%d/owner", unlinked.ID)
	assign := func(id any, past bool) map[string]any {
		return map[string]any{"user_id": id, "include_past_sessions": past}
	}

	outsider := client.Create(factories.User)
	client.ActingAs(&owner).PatchJSON(path, assign(outsider.ID, true)).AssertStatus(422)
	if _, err := spanley.AddMemberToOrganization(ctx, org, &outsider, models.RoleViewer, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&outsider).PatchJSON(path, assign(ada.ID, true)).AssertStatus(403)
	client.AssertDatabaseHas("devices", db.Values{"id": unlinked.ID, "user_id": nil})

	client.ActingAs(&owner).PatchJSON(path, assign(ada.ID, true)).AssertOK()
	client.AssertDatabaseHas("trace_sessions", db.Values{"device_id": unlinked.ID, "user_id": ada.ID, "team_id": team.ID})
	client.AssertDatabaseHas("audit_logs", db.Values{"action": "device.assigned", "target_id": fmt.Sprint(unlinked.ID)})

	// `unlinked` still holds no owner, like an upload that began before the assignment.
	next := exampleSession()
	next.ExternalSessionID = "in-flight"
	ingest(t, client, org, unlinked, next)
	client.AssertDatabaseHas("trace_sessions", db.Values{"external_session_id": "in-flight", "user_id": ada.ID, "team_id": team.ID})

	// Handing the laptop over keeps past work with the person who did it.
	client.ActingAs(&owner).PatchJSON(path, assign(owner.ID, false)).AssertOK()
	client.AssertDatabaseHas("devices", db.Values{"id": unlinked.ID, "user_id": owner.ID})
	client.AssertDatabaseHas("trace_sessions", db.Values{"external_session_id": "in-flight", "user_id": ada.ID})

	client.ActingAs(&owner).PatchJSON(path, assign(nil, true)).AssertOK()
	client.AssertDatabaseHas("trace_sessions", db.Values{"external_session_id": "in-flight", "user_id": nil, "team_id": nil})

	second, err := spanley.CreateOrganizationForUser(ctx, &outsider, "Elsewhere", nil)
	if err != nil {
		t.Fatal(err)
	}
	foreign := client.Create(factories.Device, func(d *models.Device) { d.OrganizationID = second.ID })
	client.ActingAs(&owner).PatchJSON(fmt.Sprintf("/devices/%d/owner", foreign.ID), assign(owner.ID, true)).AssertStatus(404)
}
