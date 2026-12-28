package settings

import (
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/jobs"
	"app/models"
	"app/services"
	"app/spanley"
)

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}

	var googleConn *models.GoogleWorkspaceConnection
	if found, err := model.Query[models.GoogleWorkspaceConnection]().
		WhereEq("organization_id", org.ID).
		First(r); err == nil {
		googleConn = &found
	}

	auditLogs, err := model.Query[models.AuditLog]().
		WhereEq("organization_id", org.ID).
		OrderByDesc("id").
		Limit(40).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	type storageBreakdown struct {
		StorageDriver string `json:"storage_driver"`
		EventCount    int64  `json:"event_count"`
		RawBytes      int64  `json:"raw_bytes"`
	}
	storageStats, err := db.Select[storageBreakdown](r, `
		select
			storage_driver,
			sum(events)::bigint as event_count,
			coalesce(sum(raw_bytes), 0)::bigint as raw_bytes
		from trace_daily_rollups
		where organization_id = ?
		group by storage_driver
	`, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	summaries, err := summaryProps(r, org, member.IsAdmin() || user.IsSuperAdmin)
	if err != nil {
		return web.Fail(err)
	}
	pendingOffload, err := svc.TraceStore.PendingOffloadCount(r, org.ID)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Settings/Index", inertia.Props{
		"organization":    org,
		"canManage":       member.IsAdmin() || user.IsSuperAdmin,
		"multiTenant":     svc.MultiTenant,
		"googleWorkspace": googleConn,
		"googleOAuth":     svc.GoogleOAuthEnabled,
		"storageStats":    storageStats,
		"pendingOffload":  pendingOffload,
		"s3Config": map[string]any{
			"configured": svc.TraceStore.S3Configured,
			"bucket":     svc.S3Bucket,
			"region":     svc.S3Region,
			"endpoint":   svc.S3Endpoint,
		},
		"auditLogs": auditLogs,
		"summaries": summaries,
	})
}

type UpdateGeneralForm struct {
	Name                       string   `json:"name"`
	Domain                     string   `json:"domain"`
	RetentionDays              int      `json:"retention_days"`
	AutoJoinByDomain           bool     `json:"auto_join_by_domain"`
	DefaultSyncIntervalSeconds int      `json:"default_sync_interval_seconds"`
	RedactSecrets              bool     `json:"redact_secrets"`
	AllowRemoteCommands        bool     `json:"allow_remote_commands"`
	AllowedAgents              []string `json:"allowed_agents"`
}

func (f *UpdateGeneralForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Domain, rule.Max(120)),
	)
}

func UpdateGeneral(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[UpdateGeneralForm]()
	if err != nil {
		return web.Fail(err)
	}

	if form.AutoJoinByDomain && services.From(r).VerifiedDomains[strings.ToLower(strings.TrimSpace(form.Domain))] != org.ID {
		return web.Invalid("domain", "The server operator must verify this domain for this workspace before enabling auto-join.")
	}
	retention := form.RetentionDays
	if retention < 7 || retention > 3650 {
		return web.Invalid("retention_days", "Choose 7 to 3650 days.")
	}
	interval := form.DefaultSyncIntervalSeconds
	if interval < 5 {
		interval = 15
	}
	allowed := form.AllowedAgents
	if len(allowed) == 0 {
		allowed = models.AllAgentTypes()
	}

	settingsVal := models.OrgSettings{
		DefaultSyncIntervalSeconds: interval,
		RedactSecrets:              form.RedactSecrets,
		AllowRemoteCommands:        form.AllowRemoteCommands,
		AllowedAgents:              allowed,
		AutoJoinByDomain:           form.AutoJoinByDomain,
	}

	var domainPtr *string
	if d := strings.ToLower(strings.TrimSpace(form.Domain)); d != "" {
		domainPtr = &d
	}

	_, err = db.Table("organizations").WhereEq("id", org.ID).Update(r, db.Values{
		"name":           form.Name,
		"domain":         domainPtr,
		"retention_days": retention,
		"settings":       db.NewJSON(settingsVal),
	})
	if err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "organization.updated", "organization", fmt.Sprintf("%d", org.ID), map[string]any{
		"name":           form.Name,
		"retention_days": retention,
	}, r.IP())

	inertia.Flash(r, "status", "Organization settings saved.")
	return web.Back()
}

type UpdateStorageForm struct {
	TraceStorageDriver string `json:"trace_storage_driver"`
}

func (f *UpdateStorageForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.TraceStorageDriver, rule.Required, rule.In(models.StorageDriverDatabase, models.StorageDriverS3)),
	)
}

func UpdateStorage(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[UpdateStorageForm]()
	if err != nil {
		return web.Fail(err)
	}

	if form.TraceStorageDriver == models.StorageDriverS3 && services.From(r).Production && !services.From(r).TraceStore.S3Configured {
		inertia.Flash(r, "error", "Configure the S3 bucket before enabling offload.")
		return web.Back()
	}
	_, err = db.Table("organizations").WhereEq("id", org.ID).Update(r, db.Values{
		"trace_storage_driver": form.TraceStorageDriver,
	})
	if err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "storage.driver_changed", "organization", fmt.Sprintf("%d", org.ID), map[string]any{
		"driver": form.TraceStorageDriver,
	}, r.IP())

	inertia.Flash(r, "status", fmt.Sprintf("Trace storage driver updated to %s.", form.TraceStorageDriver))
	return web.Back()
}

func MigrateToS3(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	svc := services.From(r)
	if svc.Production && !svc.TraceStore.S3Configured {
		inertia.Flash(r, "error", "Configure the S3 bucket before enabling offload.")
		return web.Back()
	}
	if _, err := queue.Dispatch(r, jobs.OffloadOrganization{OrganizationID: org.ID}); err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "storage.migrated_to_s3", "organization", fmt.Sprintf("%d", org.ID), map[string]any{
		"queued": true,
	}, r.IP())

	inertia.Flash(r, "status", "Queued background offload of PostgreSQL trace payloads to object storage.")
	return web.Back()
}

type GoogleWorkspaceForm struct {
	Domain             string `json:"domain"`
	ClientID           string `json:"client_id"`
	ClientSecret       string `json:"client_secret"`
	AdminEmail         string `json:"admin_email"`
	ServiceAccountJSON string `json:"service_account_json"`
	AutoProvisionUsers bool   `json:"auto_provision_users"`
	AutoSyncGroups     bool   `json:"auto_sync_groups"`
	DefaultRole        string `json:"default_role"`
}

func (f *GoogleWorkspaceForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Domain, rule.Required, rule.Max(120)),
		rule.Field(&f.DefaultRole, rule.In(models.RoleAdmin, models.RoleMember, models.RoleViewer)),
	)
}

func SaveGoogleWorkspace(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[GoogleWorkspaceForm]()
	if err != nil {
		return web.Fail(err)
	}

	domain := strings.ToLower(strings.TrimSpace(form.Domain))
	role := form.DefaultRole
	if role == "" {
		role = models.RoleMember
	}

	encrypt := func(value string) (*string, error) {
		if strings.TrimSpace(value) == "" {
			return nil, nil
		}
		encrypted, err := crypt.EncryptString(r, value)
		return &encrypted, err
	}
	secret, err := encrypt(form.ClientSecret)
	if err != nil {
		return web.Fail(err)
	}
	account, err := encrypt(form.ServiceAccountJSON)
	if err != nil {
		return web.Fail(err)
	}
	existing, err := model.Query[models.GoogleWorkspaceConnection]().
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if db.IsNotFound(err) {
		conn := models.GoogleWorkspaceConnection{
			OrganizationID:              org.ID,
			Domain:                      domain,
			ClientID:                    strPtr(form.ClientID),
			ClientSecretEncrypted:       secret,
			ServiceAccountJSONEncrypted: account,
			AdminEmail:                  strPtr(form.AdminEmail),
			AutoProvisionUsers:          form.AutoProvisionUsers,
			AutoSyncGroups:              form.AutoSyncGroups,
			DefaultRole:                 role,
			SyncStatus:                  "idle",
		}
		if err := model.Create(r, &conn); err != nil {
			return web.Fail(err)
		}
	} else {
		vals := db.Values{
			"domain":               domain,
			"client_id":            strPtr(form.ClientID),
			"admin_email":          strPtr(form.AdminEmail),
			"auto_provision_users": form.AutoProvisionUsers,
			"auto_sync_groups":     form.AutoSyncGroups,
			"default_role":         role,
		}
		if strings.TrimSpace(form.ClientSecret) != "" {
			vals["client_secret_encrypted"] = secret
		}
		if strings.TrimSpace(form.ServiceAccountJSON) != "" {
			vals["service_account_json_encrypted"] = account
		}
		if _, err := db.Table("google_workspace_connections").WhereEq("id", existing.ID).Update(r, vals); err != nil {
			return web.Fail(err)
		}
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "google_workspace.configured", "google_workspace", domain, map[string]any{
		"auto_provision_users": form.AutoProvisionUsers,
		"auto_sync_groups":     form.AutoSyncGroups,
	}, r.IP())

	inertia.Flash(r, "status", "Google Workspace connection saved.")
	return web.Back()
}

type SyncGoogleForm struct {
	AccessToken string `json:"access_token"`
	DemoMode    bool   `json:"demo_mode"`
}

func SyncGoogleWorkspace(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	conn, err := model.Query[models.GoogleWorkspaceConnection]().
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		inertia.Flash(r, "error", "Save your Google Workspace domain configuration before syncing.")
		return web.Back()
	}

	form, err := r.Bind[SyncGoogleForm]()
	if err != nil {
		return web.Fail(err)
	}
	demo := form.DemoMode

	summary, err := spanley.SyncGoogleWorkspace(r, org, &conn, strings.TrimSpace(form.AccessToken), demo)
	if err != nil {
		inertia.Flash(r, "error", "Google Workspace sync failed: "+err.Error())
		return web.Back()
	}

	if demo {
		inertia.Flash(r, "status", fmt.Sprintf("Preview for %s. %s", conn.Domain, strings.Join(summary.Warnings, " ")))
		return web.Back()
	}
	spanley.RecordAudit(r, org.ID, &user.ID, nil, "google_workspace.synced", "google_workspace", conn.Domain, map[string]any{
		"users_imported":  summary.UsersImported,
		"groups_imported": summary.GroupsImported,
		"mode":            summary.Mode,
	}, r.IP())

	inertia.Flash(r, "status", fmt.Sprintf(
		"Google Workspace synced (%s): %d new users, %d updated, %d new groups.",
		summary.Mode, summary.UsersImported, summary.UsersUpdated, summary.GroupsImported,
	))
	return web.Back()
}

type SwitchOrgForm struct {
	OrganizationID int64 `json:"organization_id"`
}

func SwitchOrganization(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	form, err := r.Bind[SwitchOrgForm]()
	if err != nil {
		return web.Fail(err)
	}

	exists, err := model.Query[models.OrganizationMember]().
		WhereEq("organization_id", form.OrganizationID).
		WhereEq("user_id", user.ID).
		WhereEq("login_disabled", false).
		Exists(r)
	if err != nil || !exists {
		return web.Abort(http.StatusForbidden)
	}

	_, err = db.Table("users").WhereEq("id", user.ID).Update(r, db.Values{
		"current_organization_id": form.OrganizationID,
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("dashboard")
}

type CreateOrgForm struct {
	Name   string `json:"name"`
	Domain string `json:"domain"`
}

func (f *CreateOrgForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Domain, rule.Max(120)),
	)
}

func CreateOrganization(r *web.Request) *web.Response {
	if !services.From(r).MultiTenant {
		return web.Abort(http.StatusForbidden)
	}
	user := models.CurrentUser(r)
	form, err := r.Validate[CreateOrgForm]()
	if err != nil {
		return web.Fail(err)
	}

	org, err := spanley.CreateOrganizationForUser(r, user, form.Name, strPtr(strings.ToLower(form.Domain)))
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", fmt.Sprintf("Created organization %s.", org.Name))
	return web.RedirectRoute("dashboard")
}

func strPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
