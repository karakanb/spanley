package feature_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth/social"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
	"app/spanley"
)

func TestInvitationRequiresIntendedAccount(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	owner, _ := model.Find[models.User](ctx, *dev.UserID)
	invited := client.Create(factories.User)
	viewer := client.Create(factories.User)
	if _, err := spanley.AddMemberToOrganization(ctx, org, &viewer, models.RoleViewer, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&owner).Post("/team/invitations", url.Values{"emails": {invited.Email}, "role": {"admin"}}).AssertOK()
	inv, err := model.Query[models.OrganizationInvitation]().First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	page := client.ActingAs(&viewer).Get("/team").AssertOK()
	if strings.Contains(page.Body, inv.Token) {
		t.Fatal("invitation exposed to viewer")
	}
	path := "/invitations/" + inv.Token + "/accept"
	client.WithoutRedirects().Post(path, url.Values{}).AssertRedirect("/login")
	client.ActingAs(&viewer).Post(path, url.Values{}).AssertStatus(403)
	client.AssertDatabaseCount("organization_members", 2)
	client.ActingAs(&invited).Post(path, url.Values{}).AssertRedirect("/dashboard")
	client.ActingAs(&invited).Post(path, url.Values{}).AssertStatus(410)
	client.AssertDatabaseHas("organization_members", db.Values{"user_id": invited.ID, "organization_id": org.ID, "role": "admin"})
}

func TestFirstBootRegistrationWithoutTokenAndOptionalLock(t *testing.T) {
	t.Run("open on empty db without bootstrap token", func(t *testing.T) {
		client := tests.New(t)
		services.From(client.Context()).Production = true
		client.WithoutRedirects().Get("/").AssertRedirect("/register")
		client.Post("/register", url.Values{
			"name":                  {"First Owner"},
			"email":                 {"owner@example.com"},
			"organization_name":     {"Acme"},
			"password":              {"supersecret123"},
			"password_confirmation": {"supersecret123"},
		}).AssertRedirect("/dashboard")
		client.AssertDatabaseCount("organizations", 1)
		client.Post("/logout", url.Values{}).AssertRedirect("/login")
		client.WithoutRedirects().Get("/").AssertRedirect("/login")
		client.WithoutRedirects().Get("/register").AssertRedirect("/login")
		client.Post("/register", url.Values{
			"name":                  {"Second User"},
			"email":                 {"second@example.com"},
			"password":              {"supersecret123"},
			"password_confirmation": {"supersecret123"},
		}).AssertStatus(403)
	})

	t.Run("enforces bootstrap token when configured", func(t *testing.T) {
		locked := tests.New(t)
		services.From(locked.Context()).BootstrapToken = "expected-secret-token"
		locked.WithoutRedirects().Post("/register", url.Values{
			"name":                  {"No Token"},
			"email":                 {"notoken@example.com"},
			"password":              {"supersecret123"},
			"password_confirmation": {"supersecret123"},
		}).AssertStatus(302)
		locked.AssertDatabaseCount("organizations", 0)
		locked.Post("/register", url.Values{
			"bootstrap_token":       {"expected-secret-token"},
			"name":                  {"Valid Owner"},
			"email":                 {"valid@example.com"},
			"organization_name":     {"Locked Org"},
			"password":              {"supersecret123"},
			"password_confirmation": {"supersecret123"},
		}).AssertRedirect("/dashboard")
		locked.AssertDatabaseCount("organizations", 1)
	})
}

func TestClosedRegistrationAndVerifiedDomain(t *testing.T) {
	client, org, _ := setupIngest(t)
	ctx := client.Context()
	org.Settings.V.AutoJoinByDomain = true
	if _, err := db.Table("organizations").WhereEq("id", org.ID).Update(ctx, db.Values{"domain": "example.com", "settings": org.Settings}); err != nil {
		t.Fatal(err)
	}
	client.Post("/register", url.Values{"email": {"new@example.com"}, "name": {"Example"}, "password": {"supersecret123"}, "password_confirmation": {"supersecret123"}}).AssertStatus(403)
	profile := &social.Profile{ID: "user123", Name: "Ada", Email: "new@example.com", EmailVerified: true, Raw: map[string]any{"hd": "example.com"}}
	client.FakeSocial(social.Google, profile).Get("/auth/google/callback").AssertRedirect("/login")
	client.AssertDatabaseCount("users", 1)
	services.From(ctx).VerifiedDomains["example.com"] = org.ID
	client.FakeSocial(social.Google, profile).Get("/auth/google/callback").AssertRedirect("/dashboard")
	client.AssertDatabaseCount("organization_members", 2)
}

func TestDirectoryPagesAndEncryptedSecrets(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	user, _ := model.Find[models.User](ctx, *dev.UserID)
	client.ActingAs(&user).Post("/settings/google-workspace", url.Values{"domain": {"example.com"}, "client_secret": {"example-secret"}, "service_account_json": {`{"example":true}`}, "default_role": {"member"}, "auto_provision_users": {"true"}, "auto_sync_groups": {"true"}}).AssertOK()
	conn, err := model.Query[models.GoogleWorkspaceConnection]().First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for v, want := range map[*string]string{conn.ClientSecretEncrypted: "example-secret", conn.ServiceAccountJSONEncrypted: `{"example":true}`} {
		if v == nil || *v == want {
			t.Fatal("expected ciphertext")
		}
		if plain, err := crypt.DecryptString(ctx, *v); err != nil || plain != want {
			t.Fatal("secret did not round trip")
		}
	}
	httpclienttest.New(client).PreventStrayRequests().
		Respond("/users*", httpclienttest.NewSequence(httpclienttest.Text(`{"nextPageToken":"p2"}`), httpclienttest.Text(`{"users":[{"id":"a","primaryEmail":"ada@example.com","name":{"fullName":"Ada"}}]}`))).
		Respond("/groups?*", httpclienttest.NewSequence(httpclienttest.Text(`{"nextPageToken":"p2"}`), httpclienttest.Text(`{"groups":[{"id":"g","name":"Core"}]}`))).
		Respond("/groups/g/members*", httpclienttest.NewSequence(httpclienttest.Text(`{"nextPageToken":"p2"}`), httpclienttest.Text(`{"members":[{"email":"ada@example.com","type":"USER"}]}`)))
	if _, err := spanley.SyncGoogleWorkspace(ctx, org, &conn, "fake-token", false); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseCount("team_members", 1)
	client.AssertDatabaseHas("users", db.Values{"email": "ada@example.com"})
}

func TestIngestAuthenticatesBeforeParsingAndBoundsWork(t *testing.T) {
	client := tests.New(t)
	org := client.Create(factories.Organization)
	client.Create(factories.Device, func(d *models.Device) { d.OrganizationID = org.ID; d.TokenHash = spanley.HashToken("example-device") })
	const path = "/api/v1/ingest/batch"
	client.WithHeader("Content-Encoding", "gzip").PostBody(path, "application/json", []byte("bad")).AssertStatus(401)
	api := client.WithToken("example-device")
	s := exampleSession()
	s.Events = append(s.Events, spanley.IngestEventInput{EventKey: "another"})
	api.PostJSON("/api/v1/ingest/large", spanley.IngestBatchRequest{Sessions: []spanley.IngestSessionInput{s}}).AssertStatus(413)
	api.PostJSON(path, spanley.IngestBatchRequest{Sessions: []spanley.IngestSessionInput{exampleSession(), {AgentType: "invalid"}}}).AssertStatus(422)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(bytes.Repeat([]byte(" "), spanley.MaxIngestBodyBytes+1)); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	api.WithHeader("Content-Encoding", "gzip").PostBody(path, "application/json", buf.Bytes()).AssertStatus(413)
	client.AssertDatabaseCount("trace_events", 0)
	api.PostJSON("/api/v1/ingest/large", spanley.IngestBatchRequest{Sessions: []spanley.IngestSessionInput{exampleSession()}}).AssertOK()
}

func TestEnrollmentBudgetAndDurablePause(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	org, err := spanley.CreateOrganizationForUser(client.Context(), &user, "Example", nil)
	if err != nil {
		t.Fatal(err)
	}
	limit := 1
	token := models.EnrollmentToken{OrganizationID: org.ID, MaxUses: &limit, Name: "Example", TokenHash: spanley.HashToken("test-enroll"), Scopes: db.NewJSON(models.AllDeviceScopes())}
	if err := model.Create(client.Context(), &token); err != nil {
		t.Fatal(err)
	}
	body := map[string]string{"enrollment_token": "test-enroll"}
	resp := client.PostJSON("/api/v1/enroll", body).AssertStatus(201)
	client.PostJSON("/api/v1/enroll", body).AssertStatus(401)
	client.AssertDatabaseCount("devices", 1)
	var enrolled struct {
		ID    int64  `json:"device_id"`
		Token string `json:"device_token"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &enrolled); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"pause", "resume"} {
		client.ActingAs(&user).Post(fmt.Sprintf("/devices/%d/commands", enrolled.ID), url.Values{"command_type": {command}}).AssertOK()
		for range 2 {
			client.WithToken(enrolled.Token).PostJSON("/api/v1/devices/heartbeat", map[string]string{}).AssertOK().AssertJSONPath("remote_config.paused", command == "pause")
		}
	}
}

func TestAnalyticsWindowAndRetention(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	user, _ := model.Find[models.User](ctx, *dev.UserID)
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -100)
	s := exampleSession()
	s.Events[0].OccurredAt = &old
	s.Events[0].OutputTokens = 900
	s.Events = append(s.Events, spanley.IngestEventInput{EventKey: "new", OccurredAt: &now, OutputTokens: 40})
	ingest(t, client, org, dev, s)
	client.ActingAs(&user).Get("/analytics?days=7").AssertOK().AssertInertiaMatches(func(p *webtest.JSON) {
		p.Equals("summary.current.tokens", 40).Equals("summary.current.events", 1).
			First("breakdown.rows", func(row *webtest.JSON) { row.Equals("tokens", 40).Equals("events", 1).Etc() }).
			Etc()
	})
	s.ExternalSessionID = "expired"
	s.Events = s.Events[:1]
	ingest(t, client, org, dev, s)
	if err := (jobs.TraceStorage{}).Handle(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseCount("trace_sessions", 1)
	client.AssertDatabaseCount("trace_events", 2)
}

func TestOffloadFailurePreservesDataAndRetryCleansReplacements(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	org.TraceStorageDriver = models.StorageDriverS3
	s := exampleSession()
	ingest(t, client, org, dev, s)
	store := spanley.NewTraceStore("s3", false)
	store.AllowLocalFallback = false
	if _, err := store.DrainUploads(ctx); err == nil {
		t.Fatal("expected unconfigured storage to defer upload")
	}
	client.AssertDatabaseHas("trace_events", db.Values{"offload_pending": true, "storage_driver": "database"})
	store.AllowLocalFallback = true
	if n, err := store.DrainUploads(ctx); err != nil || n != 1 {
		t.Fatalf("retry: %d, %v", n, err)
	}
	client.AssertDatabaseCount("trace_object_cleanup", 0)
	s.Events[0].RawPayload = json.RawMessage(`{"text":"Done","result":2}`)
	ingest(t, client, org, dev, s)
	client.AssertDatabaseCount("trace_object_cleanup", 1)
	store.AllowLocalFallback = false
	if err := store.CleanObjects(ctx, 5); err == nil {
		t.Fatal("expected cleanup to defer")
	}
	client.AssertDatabaseCount("trace_object_cleanup", 1)
	store.AllowLocalFallback = true
	if err := store.CleanObjects(ctx, 5); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseCount("trace_object_cleanup", 0)
	if n, err := store.DrainUploads(ctx); err != nil || n != 1 {
		t.Fatalf("offload: %d, %v", n, err)
	}
	ev, err := model.Query[models.TraceEvent]().First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := store.LoadPayload(ctx, &ev)
	if err != nil || !strings.Contains(string(payload), "2") {
		t.Fatal("replacement payload missing")
	}
}

func TestDeviceApprovalEncryptedAndExpiresBeforeHandoff(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	user, _ := model.Find[models.User](ctx, *dev.UserID)
	resp := client.PostJSON("/api/v1/auth/device/start", map[string]string{"hostname": "example"}).AssertStatus(201)
	var grant struct {
		Code     string `json:"device_code"`
		UserCode string `json:"user_code"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &grant); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&user).Post("/device", url.Values{"user_code": {grant.UserCode}, "organization_id": {fmt.Sprint(org.ID)}, "decision": {"approve"}}).AssertRedirect("/devices")
	record, err := model.Query[models.DeviceAuthCode]().First(ctx)
	if err != nil || record.ApprovedTokenEncrypted == nil {
		t.Fatal("missing handoff")
	}
	plain, err := crypt.DecryptString(ctx, *record.ApprovedTokenEncrypted)
	if err != nil || !strings.HasPrefix(plain, spanley.PrefixDeviceToken) {
		t.Fatal("expected encrypted device token")
	}
	if _, err := db.Table("device_auth_codes").WhereEq("id", record.ID).Update(ctx, db.Values{"expires_at": time.Now().UTC().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	client.PostJSON("/api/v1/auth/device/poll", map[string]string{"device_code": grant.Code}).AssertStatus(410)
	client.AssertDatabaseHas("device_auth_codes", db.Values{"id": record.ID, "status": "expired", "approved_token_encrypted": nil})
}

func TestRemovedMemberStaysRemovedAcrossLoginAndDirectoryRefresh(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	admin, _ := model.Find[models.User](ctx, *dev.UserID)
	employee := client.Create(factories.User)
	if _, err := spanley.AddMemberToOrganization(ctx, org, &employee, models.RoleMember, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	member, err := model.Query[models.OrganizationMember]().WhereEq("user_id", employee.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	team := models.Team{Name: "Core", Slug: "core", OrganizationID: org.ID}
	if err := model.Create(ctx, &team); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.TeamMember{OrganizationID: org.ID, TeamID: team.ID, UserID: employee.ID, Role: "member"}); err != nil {
		t.Fatal(err)
	}
	laptop := client.Create(factories.Device, func(d *models.Device) { d.OrganizationID = org.ID; d.UserID = &employee.ID })
	client.ActingAs(&admin).Delete(fmt.Sprintf("/team/members/%d", member.ID)).AssertOK()
	client.ActingAs(&employee).Get("/dashboard").AssertInertia("Auth/NoOrganization")
	client.AssertDatabaseCount("team_members", 0)
	client.AssertDatabaseHas("devices", db.Values{"id": laptop.ID, "status": "revoked"})
	_, domain, _ := strings.Cut(employee.Email, "@")
	conn := models.GoogleWorkspaceConnection{OrganizationID: org.ID, Domain: strings.ToLower(domain), AutoProvisionUsers: true, AutoSyncGroups: false}
	if err := model.Create(ctx, &conn); err != nil {
		t.Fatal(err)
	}
	saved, err := model.Find[models.GoogleWorkspaceConnection](ctx, conn.ID)
	if err != nil || saved.AutoSyncGroups {
		t.Fatal("group synchronization should remain disabled")
	}
	httpclienttest.New(client).PreventStrayRequests().Respond("/users*", httpclienttest.JSON(map[string]any{"users": []map[string]string{{"id": "test", "primaryEmail": employee.Email}}}))
	if _, err := spanley.SyncGoogleWorkspace(ctx, org, &saved, "test", false); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseCount("organization_members", 1)
}

func TestOwnershipChangesRequireAnotherCurrentOwner(t *testing.T) {
	client, org, dev := setupIngest(t)
	ctx := client.Context()
	owner, err := model.Find[models.User](ctx, *dev.UserID)
	if err != nil {
		t.Fatal(err)
	}
	delegate := client.Create(factories.User)
	if _, err := spanley.AddMemberToOrganization(ctx, org, &delegate, models.RoleAdmin, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	path := func(id int64) string {
		m, err := model.Query[models.OrganizationMember]().WhereEq("organization_id", org.ID).WhereEq("user_id", id).First(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("/team/members/%d", m.ID)
	}
	ownerPath, adminPath := path(owner.ID), path(delegate.ID)
	demote := map[string]string{"role": "member"}
	promote := map[string]string{"role": "owner"}
	client.ActingAs(&owner).PatchJSON(ownerPath, demote).AssertStatus(403)
	client.ActingAs(&delegate).PatchJSON(ownerPath, demote).AssertStatus(403)
	client.ActingAs(&delegate).PatchJSON(adminPath, promote).AssertStatus(403)
	client.ActingAs(&delegate).DeleteJSON(ownerPath, nil).AssertStatus(403)
	client.ActingAs(&owner).PatchJSON(adminPath, promote).AssertOK()
	client.ActingAs(&delegate).DeleteJSON(ownerPath, nil).AssertOK()
	client.AssertDatabaseHas("organization_members", db.Values{"organization_id": org.ID, "user_id": delegate.ID, "role": "owner"})
	client.AssertDatabaseHas("devices", db.Values{"id": dev.ID, "status": "revoked"})
}
