package apihandler

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/spanley"
	"app/telemetry"
)

func Health(r *web.Request) *web.Response {
	svc := services.From(r)
	return web.JSON(map[string]any{
		"status":       "ok",
		"service":      "spanley",
		"framework":    "laravel-go/" + laravel.Version,
		"multi_tenant": svc.MultiTenant,
		"time":         time.Now().UTC().Format(time.RFC3339),
	})
}

type StartDeviceAuthInput struct {
	Hostname      string   `json:"hostname"`
	OS            string   `json:"os"`
	Arch          string   `json:"arch"`
	OSUsername    string   `json:"os_username"`
	GitEmail      string   `json:"git_email"`
	DaemonVersion string   `json:"daemon_version"`
	Scopes        []string `json:"scopes"`
}

func StartDeviceAuth(r *web.Request) *web.Response {
	in, err := r.Bind[StartDeviceAuthInput]()
	if err != nil {
		return web.Fail(err)
	}
	if strings.TrimSpace(in.Hostname) == "" {
		in.Hostname = "unknown-host"
	}
	if strings.TrimSpace(in.OS) == "" {
		in.OS = "unknown"
	}
	if strings.TrimSpace(in.Arch) == "" {
		in.Arch = "unknown"
	}
	if strings.TrimSpace(in.DaemonVersion) == "" {
		in.DaemonVersion = "0.1.0"
	}
	scopes := sanitizeScopes(in.Scopes)
	if len(scopes) == 0 {
		scopes = models.AllDeviceScopes()
	}

	rawCode, _, codeHash, err := spanley.GenerateToken(spanley.PrefixDeviceCode)
	if err != nil {
		return web.Fail(err)
	}
	userCode, err := spanley.GenerateUserCode()
	if err != nil {
		return web.Fail(err)
	}

	var gitEmail *string
	if strings.TrimSpace(in.GitEmail) != "" {
		e := strings.ToLower(strings.TrimSpace(in.GitEmail))
		gitEmail = &e
	}

	expiresAt := time.Now().UTC().Add(15 * time.Minute)
	record := models.DeviceAuthCode{
		DeviceCodeHash:  codeHash,
		UserCode:        userCode,
		Hostname:        in.Hostname,
		OS:              in.OS,
		Arch:            in.Arch,
		OSUsername:      in.OSUsername,
		GitEmail:        gitEmail,
		DaemonVersion:   in.DaemonVersion,
		RequestedScopes: db.NewJSON(scopes),
		Status:          "pending",
		ExpiresAt:       expiresAt,
	}
	if err := model.Create(r, &record); err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	baseURL := strings.TrimRight(svc.AppURL, "/")
	return web.Created(map[string]any{
		"device_code":               rawCode,
		"user_code":                 userCode,
		"verification_uri":          baseURL + "/device",
		"verification_uri_complete": baseURL + "/device?code=" + userCode,
		"expires_in":                900,
		"interval":                  3,
	})
}

type PollDeviceAuthInput struct {
	DeviceCode string `json:"device_code"`
}

func PollDeviceAuth(r *web.Request) *web.Response {
	in, err := r.Bind[PollDeviceAuthInput]()
	if err != nil {
		return web.Fail(err)
	}
	if strings.TrimSpace(in.DeviceCode) == "" {
		return web.JSON(map[string]any{"error": "invalid_request"}).WithStatus(http.StatusBadRequest)
	}

	hash := spanley.HashToken(in.DeviceCode)
	code, err := model.Query[models.DeviceAuthCode]().
		WhereEq("device_code_hash", hash).
		First(r)
	if err != nil {
		return web.JSON(map[string]any{"error": "invalid_grant"}).WithStatus(http.StatusNotFound)
	}

	if time.Now().UTC().After(code.ExpiresAt) && (code.Status == "pending" || code.Status == "approved") {
		if _, err := db.Table("device_auth_codes").WhereEq("id", code.ID).WhereEq("status", code.Status).Update(r, db.Values{"status": "expired", "approved_token_encrypted": nil}); err != nil {
			return web.Fail(err)
		}
		return web.JSON(map[string]any{"status": "expired", "error": "expired_token"}).WithStatus(http.StatusGone)
	}

	switch code.Status {
	case "pending":
		return web.JSON(map[string]any{"status": "pending", "error": "authorization_pending"}).WithStatus(http.StatusAccepted)
	case "denied":
		return web.JSON(map[string]any{"status": "denied", "error": "access_denied"}).WithStatus(http.StatusForbidden)
	case "consumed":
		return web.JSON(map[string]any{"status": "consumed", "error": "already_consumed"}).WithStatus(http.StatusConflict)
	case "approved":
		if code.ApprovedTokenEncrypted == nil || code.OrganizationID == nil || code.DeviceID == nil {
			return web.JSON(map[string]any{"error": "server_error"}).WithStatus(http.StatusInternalServerError)
		}
		rawToken, err := crypt.DecryptString(r, *code.ApprovedTokenEncrypted)
		if err != nil {
			return web.Fail(err)
		}
		org, err := model.Find[models.Organization](r, *code.OrganizationID)
		if err != nil {
			return web.Fail(err)
		}
		dev, err := model.Query[models.Device]().WhereEq("id", *code.DeviceID).WhereEq("organization_id", org.ID).WhereEq("token_hash", spanley.HashToken(rawToken)).First(r)
		if err != nil || dev.Status == "revoked" {
			return web.Abort(http.StatusForbidden)
		}
		n, err := db.Table("device_auth_codes").WhereEq("id", code.ID).WhereEq("status", "approved").WhereGt("expires_at", time.Now().UTC()).Update(r, db.Values{"status": "consumed", "approved_token_encrypted": nil})
		if err != nil {
			return web.Fail(err)
		}
		if n != 1 {
			return web.JSON(map[string]any{"error": "already_consumed"}).WithStatus(http.StatusConflict)
		}

		applyAgentPolicy(&dev, &org)
		return web.JSON(map[string]any{
			"status":       "approved",
			"device_token": rawToken,
			"device_id":    dev.ID,
			"device_name":  dev.Name,
			"scopes":       dev.Scopes.V,
			"organization": map[string]any{
				"id":   org.ID,
				"name": org.Name,
				"slug": org.Slug,
			},
			"remote_config":  dev.RemoteConfig.V,
			"watched_agents": dev.WatchedAgents.V,
		})
	default:
		return web.JSON(map[string]any{"status": code.Status, "error": "expired_token"}).WithStatus(http.StatusGone)
	}
}

type EnrollInput struct {
	EnrollmentToken string `json:"enrollment_token"`
	Name            string `json:"name"`
	Hostname        string `json:"hostname"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	OSUsername      string `json:"os_username"`
	GitEmail        string `json:"git_email"`
	DaemonVersion   string `json:"daemon_version"`
}

func Enroll(r *web.Request) *web.Response {
	in, err := r.Bind[EnrollInput]()
	if err != nil {
		return web.Fail(err)
	}

	rawEnroll := strings.TrimSpace(in.EnrollmentToken)
	if rawEnroll == "" {
		rawEnroll = bearerToken(r)
	}
	if rawEnroll == "" {
		return web.JSON(map[string]any{"error": "missing enrollment_token"}).WithStatus(http.StatusUnauthorized)
	}

	tokenHash := spanley.HashToken(rawEnroll)
	enr, err := model.Query[models.EnrollmentToken]().
		WhereEq("token_hash", tokenHash).
		First(r)
	if err != nil || !enr.IsUsable(time.Now().UTC()) {
		return web.JSON(map[string]any{"error": "invalid, expired, or revoked enrollment token"}).WithStatus(http.StatusUnauthorized)
	}

	org, err := model.Find[models.Organization](r, enr.OrganizationID)
	if err != nil {
		return web.Fail(err)
	}

	// Git email is self-reported metadata. Only browser approval proves account ownership.
	gitEmail := strings.ToLower(strings.TrimSpace(in.GitEmail))
	rawDevToken, devPrefix, devHash, err := spanley.GenerateToken(spanley.PrefixDeviceToken)
	if err != nil {
		return web.Fail(err)
	}

	hostname := strings.TrimSpace(in.Hostname)
	if hostname == "" {
		hostname = "unknown-host"
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = hostname
	}
	daemonVersion := strings.TrimSpace(in.DaemonVersion)
	if daemonVersion == "" {
		daemonVersion = "0.1.0"
	}

	var gitEmailPtr *string
	if gitEmail != "" {
		gitEmailPtr = &gitEmail
	}
	now := time.Now().UTC()
	ip := r.IP()

	allowedAgents := org.Settings.V.AllowedAgents
	if len(allowedAgents) == 0 {
		allowedAgents = models.AllAgentTypes()
	}

	remoteCfg := models.RemoteConfigFor(org.Settings.V)

	dev := models.Device{
		OrganizationID: org.ID,

		EnrollmentTokenID: &enr.ID,
		Name:              name,
		Hostname:          hostname,
		OS:                defaultIfEmpty(in.OS, "unknown"),
		Arch:              defaultIfEmpty(in.Arch, "unknown"),
		OSUsername:        in.OSUsername,
		GitEmail:          gitEmailPtr,
		DaemonVersion:     daemonVersion,
		TokenPrefix:       devPrefix,
		TokenHash:         devHash,
		Scopes:            enr.Scopes,
		Status:            "active",
		WatchedAgents:     db.NewJSON(allowedAgents),
		RemoteConfig:      db.NewJSON(remoteCfg),
		LastSeenAt:        &now,
		LastIP:            &ip,
	}
	unavailable := errors.New("enrollment token unavailable")
	err = db.Transaction(r, func(ctx context.Context) error {
		result, err := db.Exec(ctx, `update enrollment_tokens set uses_count=uses_count+1
 where id=? and revoked_at is null and (expires_at is null or expires_at>?)
 and (max_uses is null or uses_count<max_uses)`, enr.ID, time.Now().UTC())
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return unavailable
		}
		return model.Create(ctx, &dev)
	})
	if errors.Is(err, unavailable) {
		return web.Abort(http.StatusUnauthorized)
	}
	if err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, nil, &dev.ID, "device.enrolled", "device", fmt.Sprintf("%d", dev.ID), map[string]any{
		"hostname":           dev.Hostname,
		"enrollment_token":   enr.Name,
		"os":                 dev.OS,
		"arch":               dev.Arch,
		"auto_linked_member": false,
	}, ip)

	applyAgentPolicy(&dev, &org)
	return web.Created(map[string]any{
		"device_token": rawDevToken,
		"device_id":    dev.ID,
		"device_name":  dev.Name,
		"scopes":       dev.Scopes.V,
		"organization": map[string]any{
			"id":   org.ID,
			"name": org.Name,
			"slug": org.Slug,
		},
		"remote_config":  dev.RemoteConfig.V,
		"watched_agents": dev.WatchedAgents.V,
	})
}

func IngestBatch(r *web.Request) *web.Response { return ingest(r, false) }
func IngestLarge(r *web.Request) *web.Response { return ingest(r, true) }

// Limit simultaneous large uploads across tenants on this process.
var largeUploads = make(chan struct{}, 2)

func ingest(r *web.Request, large bool) *web.Response {
	dev, org, errResp := authenticateDevice(r, models.ScopeIngestWrite)
	if errResp != nil {
		return errResp
	}

	if dev.Status == "paused" || dev.RemoteConfig.V.Paused {
		return web.JSON(map[string]any{
			"status":  "paused",
			"message": "Device collection is paused by organization policy.",
		}).WithStatus(http.StatusLocked)
	}

	svc := services.From(r)

	// Server-side per-device and per-organization ingestion rate limiting.
	devLimit := rate.PerMinute(svc.DeviceIngestPerMinute)
	devStatus, err := rate.Attempt(r, fmt.Sprintf("ingest:dev:%d", dev.ID), devLimit)
	if err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			waitSec := max(int(math.Ceil(tooMany.RetryAfter.Seconds())), 1)
			return web.JSON(map[string]any{
				"error":               "rate_limit_exceeded",
				"scope":               "device",
				"retry_after_seconds": waitSec,
			}).WithStatus(http.StatusTooManyRequests).
				WithHeader("Retry-After", strconv.Itoa(waitSec)).
				WithHeader("X-RateLimit-Limit", strconv.Itoa(svc.DeviceIngestPerMinute)).
				WithHeader("X-RateLimit-Remaining", "0")
		}
		return web.Fail(err)
	}

	orgLimit := rate.PerMinute(svc.OrgIngestPerMinute)
	if _, err := rate.Attempt(r, fmt.Sprintf("ingest:org:%d", org.ID), orgLimit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			waitSec := max(int(math.Ceil(tooMany.RetryAfter.Seconds())), 1)
			return web.JSON(map[string]any{
				"error":               "rate_limit_exceeded",
				"scope":               "organization",
				"retry_after_seconds": waitSec,
			}).WithStatus(http.StatusTooManyRequests).
				WithHeader("Retry-After", strconv.Itoa(waitSec)).
				WithHeader("X-RateLimit-Limit", strconv.Itoa(svc.OrgIngestPerMinute)).
				WithHeader("X-RateLimit-Remaining", "0")
		}
		return web.Fail(err)
	}

	if large {
		select {
		case largeUploads <- struct{}{}:
			defer func() { <-largeUploads }()
		default:
			return web.JSON(map[string]string{"error": "busy"}).WithStatus(429).WithHeader("Retry-After", "5")
		}
	}
	var req spanley.IngestBatchRequest
	if resp := decodeIngest(r, &req, large); resp != nil {
		return resp
	}
	for _, session := range req.Sessions {
		if !slices.Contains(dev.WatchedAgents.V, session.AgentType) {
			return web.JSON(map[string]string{"error": "agent_not_enabled", "agent": session.AgentType}).WithStatus(http.StatusForbidden)
		}
	}
	result, err := spanley.IngestBatch(r, svc.TraceStore, svc.Pricing, org, dev, req)
	if err != nil {
		return web.Fail(err)
	}
	if result.EventsInserted > 0 {
		telemetry.TrackHourly("traces.ingested")
	}

	return web.JSON(map[string]any{
		"ok":                true,
		"sessions_upserted": result.SessionsUpserted,
		"events_inserted":   result.EventsInserted,
		"events_updated":    result.EventsUpdated,
		"events_skipped":    result.EventsSkipped,
		"bytes_stored":      result.BytesStored,
		"storage_driver":    org.TraceStorageDriver,
	}).WithHeader("X-RateLimit-Limit", strconv.Itoa(svc.DeviceIngestPerMinute)).
		WithHeader("X-RateLimit-Remaining", strconv.Itoa(devStatus.Remaining))
}

type HeartbeatInput struct {
	DaemonVersion string   `json:"daemon_version"`
	OS            string   `json:"os"`
	Arch          string   `json:"arch"`
	WatchedAgents []string `json:"watched_agents"`
}

func Heartbeat(r *web.Request) *web.Response {
	dev, org, errResp := authenticateDevice(r, models.ScopeConfigRead)
	if errResp != nil {
		return errResp
	}

	in, _ := r.Bind[HeartbeatInput]()
	now := time.Now().UTC()
	ip := r.IP()

	// last_seen_at is indexed, so refresh it only once it is a minute stale, and skip the write entirely
	// when nothing else changed either.
	updates := db.Values{}
	if dev.LastSeenAt == nil || now.Sub(*dev.LastSeenAt) >= time.Minute {
		updates["last_seen_at"] = now
	}
	if dev.LastIP == nil || *dev.LastIP != ip {
		updates["last_ip"] = ip
	}
	if v := strings.TrimSpace(in.DaemonVersion); v != "" && v != dev.DaemonVersion {
		updates["daemon_version"] = v
	}
	if len(updates) > 0 {
		if _, err := db.Table("devices").WhereEq("id", dev.ID).Update(r, updates); err != nil {
			return web.Fail(err)
		}
	}

	pendingCommands, err := claimCommands(r, dev, 10)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"ok":                        true,
		"device_id":                 dev.ID,
		"status":                    dev.Status,
		"organization":              org.Slug,
		"remote_config":             dev.RemoteConfig.V,
		"watched_agents":            dev.WatchedAgents.V,
		"pending_commands":          pendingCommands,
		"authoritative_pause":       true,
		"ingest_rate_limit_per_min": services.From(r).DeviceIngestPerMinute,
		"server_time":               now.Format(time.RFC3339),
	})
}

func ListCommands(r *web.Request) *web.Response {
	dev, _, errResp := authenticateDevice(r, models.ScopeCommandExec)
	if errResp != nil {
		return errResp
	}

	cmds, err := claimCommands(r, dev, 20)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"commands": cmds})
}

// Both polling paths share a delivery lease. A lost response makes a command
// eligible again without racing the next heartbeat or overwriting a result.
func claimCommands(ctx context.Context, dev *models.Device, limit int) ([]models.DeviceCommand, error) {
	if !dev.HasScope(models.ScopeCommandExec) || !dev.RemoteConfig.V.AllowRemoteCommands {
		return []models.DeviceCommand{}, nil
	}
	now := time.Now().UTC()
	return db.Select[models.DeviceCommand](ctx, `
  with ready as (
   select id from device_commands
   where device_id = ? and organization_id = ?
     and (status = 'pending' or (status = 'dispatched' and (dispatched_at is null or dispatched_at < ?)))
   order by id limit ? for update skip locked
  ), claimed as (
   update device_commands c set status = 'dispatched', dispatched_at = ?
   from ready where c.id = ready.id returning c.*
  )
  select * from claimed order by id
 `, dev.ID, dev.OrganizationID, now.Add(-5*time.Minute), limit, now)
}

type CommandResultInput struct {
	Status   string `json:"status"`
	Output   string `json:"output"`
	ExitCode int    `json:"exit_code"`
}

func ReportCommandResult(r *web.Request) *web.Response {
	dev, org, errResp := authenticateDevice(r, models.ScopeCommandExec)
	if errResp != nil {
		return errResp
	}

	cmdID, err := r.PathInt("command")
	if err != nil {
		return web.Fail(err)
	}

	cmd, err := model.Query[models.DeviceCommand]().
		WhereEq("id", cmdID).
		WhereEq("device_id", dev.ID).
		First(r)
	if err != nil {
		return web.JSON(map[string]any{"error": "command not found"}).WithStatus(http.StatusNotFound)
	}

	in, err := r.Bind[CommandResultInput]()
	if err != nil {
		return web.Fail(err)
	}

	status := in.Status
	if status != "completed" && status != "failed" {
		if in.ExitCode == 0 {
			status = "completed"
		} else {
			status = "failed"
		}
	}

	now := time.Now().UTC()
	n, err := db.Table("device_commands").WhereEq("id", cmd.ID).WhereEq("device_id", dev.ID).WhereEq("status", "dispatched").Update(r, db.Values{
		"status":       status,
		"output":       in.Output,
		"exit_code":    in.ExitCode,
		"completed_at": now,
	})
	if err != nil {
		return web.Fail(err)
	}

	if n == 0 {
		current, err := model.Query[models.DeviceCommand]().WhereEq("id", cmd.ID).WhereEq("device_id", dev.ID).First(r)
		if err != nil {
			return web.Fail(err)
		}
		if current.Status != "completed" && current.Status != "failed" {
			return web.Abort(http.StatusConflict)
		}
		return web.JSON(map[string]any{"ok": true, "status": current.Status})
	}
	spanley.RecordAudit(r, org.ID, nil, &dev.ID, "device.command_completed", "device_command", fmt.Sprintf("%d", cmd.ID), map[string]any{
		"command_type": cmd.CommandType,
		"status":       status,
		"exit_code":    in.ExitCode,
	}, r.IP())

	return web.JSON(map[string]any{"ok": true, "status": status})
}

func authenticateDevice(r *web.Request, requiredScope string) (*models.Device, *models.Organization, *web.Response) {
	raw := bearerToken(r)
	if raw == "" {
		return nil, nil, web.JSON(map[string]any{"error": "missing bearer token"}).WithStatus(http.StatusUnauthorized)
	}

	hash := spanley.HashToken(raw)
	dev, err := model.Query[models.Device]().WhereEq("token_hash", hash).First(r)
	if err != nil {
		return nil, nil, web.JSON(map[string]any{"error": "invalid device token"}).WithStatus(http.StatusUnauthorized)
	}
	if dev.UserID != nil {
		member, err := model.Query[models.OrganizationMember]().WhereEq("user_id", *dev.UserID).WhereEq("organization_id", dev.OrganizationID).Exists(r)
		if err != nil {
			return nil, nil, web.Fail(err)
		}
		if !member {
			return nil, nil, web.Abort(http.StatusForbidden)
		}
	}
	if dev.Status == "revoked" {
		return nil, nil, web.JSON(map[string]any{"error": "device token has been revoked"}).WithStatus(http.StatusForbidden)
	}
	if requiredScope != "" && !dev.HasScope(requiredScope) {
		return nil, nil, web.JSON(map[string]any{
			"error":          "insufficient_scope",
			"required_scope": requiredScope,
		}).WithStatus(http.StatusForbidden)
	}

	org, err := model.Find[models.Organization](r, dev.OrganizationID)
	if err != nil {
		return nil, nil, web.JSON(map[string]any{"error": "organization not found"}).WithStatus(http.StatusUnauthorized)
	}

	applyAgentPolicy(&dev, &org)
	return &dev, &org, nil
}

// Apply restrictions to the request's copy only. Keep the configured device
// list intact so an organization policy change takes effect on the next poll.
func applyAgentPolicy(dev *models.Device, org *models.Organization) {
	allowed := org.Settings.V.AllowedAgents
	watched := make([]string, 0, len(dev.WatchedAgents.V))
	for _, agent := range dev.WatchedAgents.V {
		if models.IsValidAgentType(agent) && (len(allowed) == 0 || slices.Contains(allowed, agent)) && !slices.Contains(watched, agent) {
			watched = append(watched, agent)
		}
	}
	dev.WatchedAgents.V = watched
	// Older clients treat an empty list as all agents.
	if len(watched) == 0 {
		dev.RemoteConfig.V.Paused = true
	}
}

func bearerToken(r *web.Request) string {
	hdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(hdr), "bearer ") {
		return strings.TrimSpace(hdr[7:])
	}
	return strings.TrimSpace(r.Header.Get("X-Spanley-Token"))
}

func sanitizeScopes(in []string) []string {
	allowed := map[string]bool{
		models.ScopeIngestWrite: true,
		models.ScopeConfigRead:  true,
		models.ScopeCommandExec: true,
	}
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if allowed[s] && !seen[s] {
			out = append(out, s)
			seen[s] = true
		}
	}
	return out
}

func defaultIfEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return strings.TrimSpace(s)
}
