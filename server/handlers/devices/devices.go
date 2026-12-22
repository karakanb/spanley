package devices

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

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

	deviceList, err := model.Query[models.Device]().
		WhereEq("organization_id", org.ID).
		With("user").
		OrderByDesc("last_seen_at").
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	tokens, _ := model.Query[models.EnrollmentToken]().
		WhereEq("organization_id", org.ID).
		OrderByDesc("id").
		Get(r)

	commands, _ := model.Query[models.DeviceCommand]().
		WhereEq("organization_id", org.ID).
		OrderByDesc("id").
		Limit(30).
		Get(r)

	teams, _ := model.Query[models.Team]().
		WhereEq("organization_id", org.ID).
		OrderBy("name").
		Get(r)

	type assignee struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	assignees := []assignee{}
	if member.IsAdmin() || user.IsSuperAdmin {
		assignees, err = db.Select[assignee](r, `
			select u.id, u.name, u.email from organization_members om join users u on u.id = om.user_id
			where om.organization_id = ? order by lower(u.name), u.id
		`, org.ID)
		if err != nil {
			return web.Fail(err)
		}
	}

	return inertia.Render("Devices/Index", inertia.Props{
		"devices":          deviceList,
		"assignees":        assignees,
		"enrollmentTokens": tokens,
		"recentCommands":   commands,
		"teams":            teams,
		"canManage":        member.IsAdmin() || user.IsSuperAdmin,
		"appUrl":           services.From(r).AppURL,
		"availableAgents":  models.AllAgentTypes(),
		"availableScopes":  models.AllDeviceScopes(),
	})
}

type UpdateDeviceForm struct {
	Name                string   `json:"name"`
	Status              string   `json:"status"`
	WatchedAgents       []string `json:"watched_agents"`
	SyncIntervalSeconds int      `json:"sync_interval_seconds"`
	RedactSecrets       *bool    `json:"redact_secrets"`
	AllowRemoteCommands *bool    `json:"allow_remote_commands"`
	Paused              *bool    `json:"paused"`
}

func Update(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	id, err := r.PathInt("device")
	if err != nil {
		return web.Fail(err)
	}

	dev, err := model.Query[models.Device]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	form, err := r.Bind[UpdateDeviceForm]()
	if err != nil {
		return web.Fail(err)
	}

	status := dev.Status
	if form.Status == "active" || form.Status == "paused" || form.Status == "revoked" {
		status = form.Status
	}

	if dev.Status == "revoked" {
		return web.Abort(http.StatusConflict)
	}
	agents := form.WatchedAgents
	if agents == nil {
		agents = dev.WatchedAgents.V
	}
	for _, agent := range agents {
		if !models.IsValidAgentType(agent) {
			return web.Invalid("watched_agents", "Choose a supported agent.")
		}
	}
	remoteCfg := dev.RemoteConfig.V
	if form.SyncIntervalSeconds != 0 {
		remoteCfg.SyncIntervalSeconds = min(3600, max(5, form.SyncIntervalSeconds))
	}
	if form.RedactSecrets != nil {
		remoteCfg.RedactSecrets = *form.RedactSecrets
	}
	if form.AllowRemoteCommands != nil {
		remoteCfg.AllowRemoteCommands = *form.AllowRemoteCommands
	}
	if form.Paused != nil {
		remoteCfg.Paused = *form.Paused
	} else if form.Status == "active" {
		remoteCfg.Paused = false
	}
	if status == "paused" {
		remoteCfg.Paused = true
	}

	name := strings.TrimSpace(form.Name)
	if name == "" {
		name = dev.Name
	}

	n, err := db.Table("devices").WhereEq("id", dev.ID).WhereEq("organization_id", org.ID).WhereEq("status", dev.Status).Update(r, db.Values{
		"name":           name,
		"status":         status,
		"watched_agents": db.NewJSON(agents),
		"remote_config":  db.NewJSON(remoteCfg),
	})
	if err != nil {
		return web.Fail(err)
	}

	if n != 1 {
		return web.Abort(http.StatusConflict)
	}
	spanley.RecordAudit(r, org.ID, &user.ID, nil, "device.updated", "device", strconv.FormatInt(dev.ID, 10), map[string]any{
		"status":         status,
		"watched_agents": agents,
	}, r.IP())

	inertia.Flash(r, "status", "Device configuration updated.")
	return web.Back()
}

type AssignDeviceForm struct {
	UserID              *int64 `json:"user_id"`
	IncludePastSessions bool   `json:"include_past_sessions"`
}

// Assign records which member a device belongs to. Devices enrolled with a shared token
// only report an unverified git email, so an admin has to say who owns them.
func Assign(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}
	id, err := r.PathInt("device")
	if err != nil {
		return web.Fail(err)
	}
	dev, err := model.Query[models.Device]().WhereEq("id", id).WhereEq("organization_id", org.ID).First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Bind[AssignDeviceForm]()
	if err != nil {
		return web.Fail(err)
	}

	notMember := errors.New("assignee is not a member")
	var sessions int64
	err = db.TransactionWithAttempts(r, 3, func(ctx context.Context) error {
		sessions = 0
		if form.UserID != nil {
			// Hold the membership so a concurrent removal also revokes this device.
			rows, err := db.Select[struct{ ID int64 }](ctx, "select id from organization_members where organization_id=? and user_id=? for share", org.ID, *form.UserID)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return notMember
			}
		}
		if _, err := db.Table("devices").WhereEq("id", dev.ID).Update(ctx, db.Values{"user_id": form.UserID}); err != nil {
			return err
		}
		if !form.IncludePastSessions {
			return nil
		}
		owner, err := spanley.LockDeviceOwner(ctx, dev.ID)
		if err != nil {
			return err
		}
		sessions, err = db.Table("trace_sessions").WhereEq("organization_id", org.ID).WhereEq("device_id", dev.ID).
			Update(ctx, db.Values{"user_id": owner.UserID, "team_id": owner.TeamID})
		return err
	})
	if errors.Is(err, notMember) {
		return web.Invalid("user_id", "Choose a member of this organization.")
	}
	if err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "device.assigned", "device", strconv.FormatInt(dev.ID, 10), map[string]any{
		"from_user_id":     dev.UserID,
		"to_user_id":       form.UserID,
		"sessions_updated": sessions,
	}, r.IP())

	if form.UserID == nil {
		inertia.Flash(r, "status", "Device unassigned.")
	} else {
		inertia.Flash(r, "status", "Device assigned.")
	}
	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	id, err := r.PathInt("device")
	if err != nil {
		return web.Fail(err)
	}

	dev, err := model.Query[models.Device]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	_, err = db.Table("devices").WhereEq("id", dev.ID).Update(r, db.Values{
		"status": "revoked",
	})
	if err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "device.revoked", "device", strconv.FormatInt(dev.ID, 10), map[string]any{
		"hostname": dev.Hostname,
	}, r.IP())

	inertia.Flash(r, "status", fmt.Sprintf("Revoked credentials for %s.", dev.Name))
	return web.Back()
}

type CreateEnrollmentTokenForm struct {
	Name          string   `json:"name"`
	TeamID        *int64   `json:"team_id"`
	Scopes        []string `json:"scopes"`
	MaxUses       *int     `json:"max_uses"`
	ExpiresInDays int      `json:"expires_in_days"`
}

func (f *CreateEnrollmentTokenForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
	)
}

func CreateEnrollmentToken(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[CreateEnrollmentTokenForm]()
	if err != nil {
		return web.Fail(err)
	}

	if form.TeamID != nil {
		if _, err := model.Query[models.Team]().WhereEq("id", *form.TeamID).WhereEq("organization_id", org.ID).First(r); err != nil {
			return web.Abort(http.StatusNotFound)
		}
	}
	raw, prefix, hash, err := spanley.GenerateToken(spanley.PrefixEnrollmentToken)
	if err != nil {
		return web.Fail(err)
	}

	scopes := form.Scopes
	if len(scopes) == 0 {
		scopes = models.AllDeviceScopes()
	}

	var expiresAt *time.Time
	if form.ExpiresInDays > 0 {
		t := time.Now().UTC().AddDate(0, 0, form.ExpiresInDays)
		expiresAt = &t
	}

	token := models.EnrollmentToken{
		OrganizationID:  org.ID,
		CreatedByUserID: &user.ID,
		TeamID:          form.TeamID,
		Name:            form.Name,
		TokenPrefix:     prefix,
		TokenHash:       hash,
		Scopes:          db.NewJSON(scopes),
		MaxUses:         form.MaxUses,
		ExpiresAt:       expiresAt,
	}
	if err := model.Create(r, &token); err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "enrollment_token.created", "enrollment_token", strconv.FormatInt(token.ID, 10), map[string]any{
		"name":   token.Name,
		"scopes": scopes,
	}, r.IP())

	inertia.Flash(r, "createdToken", raw)
	inertia.Flash(r, "status", "Enrollment token created. Copy it now — it will only be shown once.")
	return web.Back()
}

func RevokeEnrollmentToken(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	id, err := r.PathInt("token")
	if err != nil {
		return web.Fail(err)
	}

	tok, err := model.Query[models.EnrollmentToken]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	now := time.Now().UTC()
	_, err = db.Table("enrollment_tokens").WhereEq("id", tok.ID).Update(r, db.Values{
		"revoked_at": now,
	})
	if err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "enrollment_token.revoked", "enrollment_token", strconv.FormatInt(tok.ID, 10), map[string]any{
		"name": tok.Name,
	}, r.IP())

	inertia.Flash(r, "status", "Enrollment token revoked.")
	return web.Back()
}

type IssueCommandForm struct {
	CommandType string         `json:"command_type"`
	Payload     map[string]any `json:"payload"`
}

func (f *IssueCommandForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.CommandType, rule.Required, rule.In("sync_now", "diagnostics", "list_sources", "pause", "resume")),
	)
}

func IssueCommand(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	id, err := r.PathInt("device")
	if err != nil {
		return web.Fail(err)
	}

	dev, err := model.Query[models.Device]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	if dev.Status == "revoked" || !dev.RemoteConfig.V.AllowRemoteCommands || !dev.HasScope(models.ScopeCommandExec) || !dev.HasScope(models.ScopeConfigRead) {
		inertia.Flash(r, "error", "This device cannot receive remote commands.")
		return web.Back()
	}

	form, err := r.Validate[IssueCommandForm]()
	if err != nil {
		return web.Fail(err)
	}

	payload := form.Payload
	if payload == nil {
		payload = map[string]any{}
	}

	cmd := models.DeviceCommand{
		OrganizationID: org.ID,
		DeviceID:       dev.ID,
		IssuedByUserID: &user.ID,
		CommandType:    form.CommandType,
		Payload:        db.NewJSON(payload),
		RequiredScope:  models.ScopeCommandExec,
		Status:         "pending",
	}
	if err := db.Transaction(r, func(ctx context.Context) error {
		if form.CommandType == "pause" || form.CommandType == "resume" {
			// The heartbeat carries the desired state even if the command response is lost.
			paused := form.CommandType == "pause"
			status := "active"
			if paused {
				status = "paused"
			}
			res, err := db.Exec(ctx, "update devices set status=?, remote_config=jsonb_set(remote_config,'{paused}',to_jsonb(?::boolean)) where id=? and organization_id=? and status<>'revoked'", status, paused, dev.ID, org.ID)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				return errors.New("device no longer active")
			}
		}
		return model.Create(ctx, &cmd)
	}); err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "device.command_issued", "device_command", strconv.FormatInt(cmd.ID, 10), map[string]any{
		"device_id":    dev.ID,
		"hostname":     dev.Hostname,
		"command_type": form.CommandType,
	}, r.IP())

	inertia.Flash(r, "status", fmt.Sprintf("Queued %s command for %s.", form.CommandType, dev.Name))
	return web.Back()
}

type DeviceAuthQuery struct {
	Code string `json:"code"`
}

func ShowDeviceAuth(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	orgs, _ := spanley.UserOrganizations(r, user.ID)
	q, _ := r.Query[DeviceAuthQuery]()

	var pending *models.DeviceAuthCode
	if c := strings.ToUpper(strings.TrimSpace(q.Code)); c != "" {
		if found, err := model.Query[models.DeviceAuthCode]().
			WhereEq("user_code", c).
			WhereEq("status", "pending").
			First(r); err == nil {
			pending = &found
		}
	}

	return inertia.Render("Devices/Authorize", inertia.Props{
		"initialCode":   strings.ToUpper(strings.TrimSpace(q.Code)),
		"pendingDevice": pending,
		"organizations": orgs,
	})
}

type ApproveDeviceAuthForm struct {
	UserCode       string   `json:"user_code"`
	OrganizationID int64    `json:"organization_id"`
	Scopes         []string `json:"scopes"`
	Decision       string   `json:"decision"`
}

func (f *ApproveDeviceAuthForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.UserCode, rule.Required),
	)
}

func ApproveDeviceAuth(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	form, err := r.Validate[ApproveDeviceAuthForm]()
	if err != nil {
		return web.Fail(err)
	}

	codeStr := strings.ToUpper(strings.TrimSpace(form.UserCode))
	authCode, err := model.Query[models.DeviceAuthCode]().
		WhereEq("user_code", codeStr).
		WhereEq("status", "pending").
		First(r)
	if err != nil || time.Now().UTC().After(authCode.ExpiresAt) {
		return web.Invalid("user_code", "Code is invalid or has expired. Run `spanley login` again.")
	}

	if form.Decision == "deny" {
		_, err = db.Table("device_auth_codes").WhereEq("id", authCode.ID).WhereEq("status", "pending").Update(r, db.Values{
			"status": "denied",
		})
		if err != nil {
			return web.Fail(err)
		}
		inertia.Flash(r, "status", "Device authorization request denied.")
		return web.Redirect("/devices")
	}

	// Verify user belongs to target org (or fall back to active org).
	orgID := form.OrganizationID
	var org *models.Organization
	if orgID > 0 {
		member, err := model.Query[models.OrganizationMember]().
			WhereEq("organization_id", orgID).
			WhereEq("user_id", user.ID).
			WhereEq("login_disabled", false).
			With("organization").
			First(r)
		if err != nil || member.Organization == nil {
			return web.Invalid("organization_id", "You do not belong to the selected organization.")
		}
		org = member.Organization
	} else {
		org, _, err = spanley.ActiveOrganization(r, user)
		if err != nil {
			return web.Fail(err)
		}
	}

	scopes := form.Scopes
	if len(scopes) == 0 {
		scopes = authCode.RequestedScopes.V
	}
	for _, scope := range scopes {
		if !slices.Contains(authCode.RequestedScopes.V, scope) {
			return web.Invalid("scopes", "Scope was not requested.")
		}
	}
	if len(scopes) == 0 {
		return web.Invalid("scopes", "Select a requested scope.")
	}
	rawToken, prefix, hash, err := spanley.GenerateToken(spanley.PrefixDeviceToken)
	if err != nil {
		return web.Fail(err)
	}

	now := time.Now().UTC()
	ip := r.IP()
	allowedAgents := org.Settings.V.AllowedAgents
	if len(allowedAgents) == 0 {
		allowedAgents = models.AllAgentTypes()
	}

	dev := models.Device{
		OrganizationID: org.ID,
		UserID:         &user.ID,
		Name:           authCode.Hostname,
		Hostname:       authCode.Hostname,
		OS:             authCode.OS,
		Arch:           authCode.Arch,
		OSUsername:     authCode.OSUsername,
		GitEmail:       authCode.GitEmail,
		DaemonVersion:  authCode.DaemonVersion,
		TokenPrefix:    prefix,
		TokenHash:      hash,
		Scopes:         db.NewJSON(scopes),
		Status:         "active",
		WatchedAgents:  db.NewJSON(allowedAgents),
		RemoteConfig:   db.NewJSON(models.RemoteConfigFor(org.Settings.V)),
		LastSeenAt:     &now,
		LastIP:         &ip,
	}
	encrypted, err := crypt.EncryptString(r, rawToken)
	if err != nil {
		return web.Fail(err)
	}
	spent := errors.New("device authorization no longer pending")
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Create(ctx, &dev); err != nil {
			return err
		}
		n, err := db.Table("device_auth_codes").WhereEq("id", authCode.ID).WhereEq("status", "pending").WhereGt("expires_at", time.Now().UTC()).Update(ctx, db.Values{
			"organization_id": org.ID, "user_id": user.ID, "device_id": dev.ID, "status": "approved",
			"approved_token_encrypted": encrypted, "approved_at": now,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return spent
		}
		return nil
	})
	if errors.Is(err, spent) {
		return web.Abort(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, &dev.ID, "device.authorized_via_cli", "device", strconv.FormatInt(dev.ID, 10), map[string]any{
		"hostname": dev.Hostname,
		"scopes":   scopes,
	}, ip)

	inertia.Flash(r, "status", fmt.Sprintf("Device %s authorized! You can return to your terminal.", dev.Hostname))
	return web.Redirect("/devices")
}
