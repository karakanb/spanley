package team

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	laravelmail "go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/rate"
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

	members, err := model.Query[models.OrganizationMember]().
		WhereEq("organization_id", org.ID).
		With("user").
		OrderBy("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	invitations := []models.OrganizationInvitation{}
	if member.IsAdmin() || user.IsSuperAdmin {
		invitations, err = model.Query[models.OrganizationInvitation]().
			WhereEq("organization_id", org.ID).
			WhereNull("accepted_at").
			With("team").
			OrderByDesc("id").
			Get(r)

		if err != nil {
			return web.Fail(err)
		}
	}
	teams, _ := model.Query[models.Team]().
		WhereEq("organization_id", org.ID).
		With("members").
		OrderBy("name").
		Get(r)

	type memberStats struct {
		UserID       int64 `json:"user_id"`
		DeviceCount  int64 `json:"device_count"`
		SessionCount int64 `json:"session_count"`
	}
	stats, _ := db.Select[memberStats](r, `
		select
			om.user_id,
			(select count(*) from devices d where d.organization_id = om.organization_id and d.user_id = om.user_id and d.status <> 'revoked')::bigint as device_count,
			(select count(*) from trace_sessions s where s.organization_id = om.organization_id and s.user_id = om.user_id)::bigint as session_count
		from organization_members om
		where om.organization_id = ?
	`, org.ID)

	return inertia.Render("Team/Index", inertia.Props{
		"members":      members,
		"invitations":  invitations,
		"teams":        teams,
		"memberStats":  stats,
		"canManage":    member.IsAdmin() || user.IsSuperAdmin,
		"linksSuffice": services.From(r).InviteLinksSuffice(),
		"appUrl":       services.From(r).AppURL,
	})
}

type MemberForm struct {
	Name   string `json:"name"`
	Email  string `json:"email" transform:"lowercase"`
	TeamID *int64 `json:"team_id"`
}

func (f *MemberForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
	)
}

// StoreMember adds someone who can own devices and sessions but cannot sign in.
// Accepting a later invitation gives them access.
func StoreMember(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, actor, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !actor.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Validate[MemberForm]()
	if err != nil {
		return web.Fail(err)
	}
	if form.TeamID != nil {
		if _, err := model.Query[models.Team]().WhereEq("id", *form.TeamID).WhereEq("organization_id", org.ID).First(r); err != nil {
			return web.Abort(http.StatusNotFound)
		}
	}

	var added models.OrganizationMember
	err = db.Transaction(r, func(ctx context.Context) error {
		person, err := model.Query[models.User]().WhereEq("email", form.Email).First(ctx)
		if db.IsNotFound(err) {
			person = models.User{Name: form.Name, Email: form.Email}
			err = model.Create(ctx, &person)
		} else if err == nil && !person.HasCredentials() {
			// Someone removed earlier and never signed in: use the name just entered.
			_, err = db.Exec(ctx, "update users set name=?, updated_at=now() where id=? and not exists(select 1 from organization_members where user_id=users.id)", form.Name, person.ID)
		}
		if err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "delete from organization_removals where organization_id=? and user_id=?", org.ID, person.ID); err != nil {
			return err
		}
		added = models.OrganizationMember{OrganizationID: org.ID, UserID: person.ID, Role: models.RoleMember, LoginDisabled: true, JoinedAt: time.Now().UTC()}
		if err := model.Create(ctx, &added); err != nil {
			return err
		}
		if form.TeamID == nil {
			return nil
		}
		return model.Create(ctx, &models.TeamMember{OrganizationID: org.ID, TeamID: *form.TeamID, UserID: person.ID, Role: "member"})
	})
	if db.IsUniqueViolation(err) {
		return web.Invalid("email", "This person is already a member.")
	}
	if err != nil {
		return web.Fail(err)
	}
	spanley.RecordAudit(r, org.ID, &user.ID, nil, "member.created", "organization_member", strconv.FormatInt(added.ID, 10), map[string]any{
		"email": form.Email, "login_disabled": true,
	}, r.IP())
	inertia.Flash(r, "status", fmt.Sprintf("%s added.", form.Name))
	return web.Back()
}

// needsAccountSetup reports whether an invited account has never been able to sign in, so its
// invitation should set a password. Directory accounts with access sign in with Google instead.
func needsAccountSetup(ctx context.Context, user *models.User) (bool, error) {
	if user.HasCredentials() {
		return false, nil
	}
	hasAccess, err := model.Query[models.OrganizationMember]().WhereEq("user_id", user.ID).WhereEq("login_disabled", false).Exists(ctx)
	return !hasAccess, err
}

type InviteForm struct {
	Emails string `json:"emails"`
	Role   string `json:"role"`
	TeamID *int64 `json:"team_id"`
}

func (f *InviteForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Emails, rule.Required),
		rule.Field(&f.Role, rule.Required, rule.In(models.RoleAdmin, models.RoleMember, models.RoleViewer)),
	)
}

func StoreInvite(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[InviteForm]()
	if err != nil {
		return web.Fail(err)
	}

	if form.TeamID != nil {
		if _, err := model.Query[models.Team]().WhereEq("id", *form.TeamID).WhereEq("organization_id", org.ID).First(r); err != nil {
			return web.Abort(http.StatusNotFound)
		}
	}
	rawParts := strings.FieldsFunc(form.Emails, func(c rune) bool {
		return c == ',' || c == '\n' || c == ';' || c == ' '
	})

	created := 0
	var lastInviteURL string
	svc := services.From(r)
	baseURL := strings.TrimRight(svc.AppURL, "/")

	for _, raw := range rawParts {
		email := strings.ToLower(strings.TrimSpace(raw))
		if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || len(email) > 255 {
			continue
		}

		tok, err := spanley.GenerateHex(24)
		if err != nil {
			return web.Fail(err)
		}

		inv := models.OrganizationInvitation{
			OrganizationID:  org.ID,
			TeamID:          form.TeamID,
			InvitedByUserID: &user.ID,
			Email:           email,
			Role:            form.Role,
			Token:           tok,
			ExpiresAt:       time.Now().UTC().AddDate(0, 0, 14),
		}
		if err := model.Create(r, &inv); err != nil {
			return web.Fail(err)
		}
		created++
		lastInviteURL = baseURL + "/invitations/" + tok
	}

	if created == 0 {
		return web.Invalid("emails", "Please enter at least one valid email address.")
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "invite.created", "organization_invitation", fmt.Sprintf("%d", created), map[string]any{
		"count": created,
		"role":  form.Role,
	}, r.IP())

	if created == 1 {
		inertia.Flash(r, "inviteUrl", lastInviteURL)
		inertia.Flash(r, "status", "Invitation created! Share the invite link below.")
	} else {
		inertia.Flash(r, "status", fmt.Sprintf("Created %d team invitations.", created))
	}
	return web.Back()
}

func RevokeInvite(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, member, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !member.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	id, err := r.PathInt("invitation")
	if err != nil {
		return web.Fail(err)
	}

	inv, err := model.Query[models.OrganizationInvitation]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	if err := model.Delete(r, &inv); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Invitation revoked.")
	return web.Back()
}

func ShowInvite(r *web.Request) *web.Response {
	token := r.PathValue("token")
	inv, err := model.Query[models.OrganizationInvitation]().
		WhereEq("token", token).
		With("organization", "team").
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	expired := time.Now().UTC().After(inv.ExpiresAt) || inv.AcceptedAt != nil
	user := models.CurrentUser(r)
	mustLogin := false
	if user == nil {
		existing, err := model.Query[models.User]().WhereEq("email", inv.Email).First(r)
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		if err == nil {
			setup, err := needsAccountSetup(r, &existing)
			if err != nil {
				return web.Fail(err)
			}
			mustLogin = !setup
		}
	}
	return inertia.Render("Team/AcceptInvite", inertia.Props{
		"mustLogin":    mustLogin,
		"needsCode":    !services.From(r).InviteLinksSuffice() && (user == nil || user.EmailVerifiedAt == nil),
		"wrongAccount": user != nil && !strings.EqualFold(user.Email, inv.Email),
		"invitation":   inv,
		"expired":      expired,
		"signedIn":     models.CurrentUser(r) != nil,
	})
}

type AcceptInviteForm struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

// Confirm mailbox ownership independently of the shareable invitation.
func SendCode(r *web.Request) *web.Response {
	svc := services.From(r)
	if svc.InviteLinksSuffice() || svc.Production && !svc.MailConfigured {
		return web.Invalid("code", "Ask your administrator to configure email delivery.")
	}
	inv, err := model.Query[models.OrganizationInvitation]().WhereEq("token", r.PathValue("token")).WhereNull("accepted_at").WhereGt("expires_at", time.Now().UTC()).First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	if _, err = rate.Attempt(r, "invite-mail:"+inv.Email, rate.PerMinute(2)); err != nil {
		return web.Fail(err)
	}
	code, err := spanley.GenerateHex(8)
	if err != nil {
		return web.Fail(err)
	}
	n, err := db.Table("organization_invitations").WhereEq("id", inv.ID).WhereNull("accepted_at").Update(r, db.Values{
		"verification_hash": spanley.HashToken(code), "verification_expires_at": time.Now().UTC().Add(15 * time.Minute),
	})
	if err != nil {
		return web.Fail(err)
	}
	if n != 1 {
		return web.Abort(http.StatusGone)
	}
	if err = laravelmail.To(laravelmail.Addr(inv.Email)).Send(r, laravelmail.Message{
		Subject: "Confirm your Spanley invitation",
		Text:    "Your Spanley verification code expires in 15 minutes. Only enter it on Spanley.\n\n" + code,
	}); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}

func AcceptInvite(r *web.Request) *web.Response {
	form, err := r.Bind[AcceptInviteForm]()
	if err != nil {
		return web.Fail(err)
	}
	inv, err := model.Query[models.OrganizationInvitation]().WhereEq("token", r.PathValue("token")).With("organization").First(r)
	if err != nil || inv.Organization == nil {
		return web.Abort(http.StatusNotFound)
	}
	if inv.AcceptedAt != nil || !time.Now().UTC().Before(inv.ExpiresAt) {
		return web.Abort(http.StatusGone)
	}
	user := models.CurrentUser(r)
	creating := user == nil
	if creating {
		existing, err := model.Query[models.User]().WhereEq("email", inv.Email).First(r)
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		if err == nil {
			setup, err := needsAccountSetup(r, &existing)
			if err != nil {
				return web.Fail(err)
			}
			if !setup {
				return web.Redirect("/login")
			}
		}
		if strings.TrimSpace(form.Name) == "" || len(form.Name) > 255 || len(form.Password) < 8 {
			return web.Invalid("password", "Enter your name and a password of at least 8 characters.")
		}
		// Zero ID unless an admin already added this person without a login.
		user = &existing
		user.Name, user.Email = strings.TrimSpace(form.Name), inv.Email
	} else if !strings.EqualFold(user.Email, inv.Email) {
		return web.Abort(http.StatusForbidden)
	}
	verify := !services.From(r).InviteLinksSuffice() && (creating || user.EmailVerifiedAt == nil)
	if verify {
		if _, err := rate.Attempt(r, fmt.Sprintf("invite-confirm:%d", inv.ID), rate.PerMinute(8)); err != nil {
			return web.Fail(err)
		}
		if inv.VerificationHash == nil || inv.VerificationExpiresAt == nil || !time.Now().UTC().Before(*inv.VerificationExpiresAt) || subtle.ConstantTimeCompare([]byte(spanley.HashToken(form.Code)), []byte(*inv.VerificationHash)) != 1 {
			return web.Invalid("code", "Request a code and enter it within 15 minutes.")
		}
	}
	if creating {
		hashed, err := hash.Make(r, form.Password)
		if err != nil {
			return web.Fail(err)
		}
		user.Password = &hashed
	}
	spent := errors.New("invitation expired or consumed")
	err = db.Transaction(r, func(ctx context.Context) error {
		now := time.Now().UTC()
		q := db.Table("organization_invitations").WhereEq("id", inv.ID).WhereNull("accepted_at").WhereGt("expires_at", now)
		if verify {
			q = q.WhereEq("verification_hash", *inv.VerificationHash).WhereGt("verification_expires_at", now)
		}
		n, err := q.Update(ctx, db.Values{"accepted_at": now, "verification_hash": nil, "verification_expires_at": nil})
		if err != nil {
			return err
		}
		if n != 1 {
			return spent
		}
		if creating {
			if verify {
				user.EmailVerifiedAt = &now
			}
			user.LastActiveAt = &now
			if user.ID == 0 {
				if err := model.Create(ctx, user); err != nil {
					return err
				}
			} else {
				n, err := db.Table("users").WhereEq("id", user.ID).WhereNull("password").WhereNull("provider_id").Update(ctx, db.Values{
					"name": user.Name, "password": user.Password, "email_verified_at": user.EmailVerifiedAt, "last_active_at": now})
				if err != nil {
					return err
				}
				if n != 1 {
					return spent
				}
			}
		} else if verify {
			if _, err := db.Table("users").WhereEq("id", user.ID).Update(ctx, db.Values{"email_verified_at": now}); err != nil {
				return err
			}
		}
		if _, err := db.Exec(ctx, "delete from organization_removals where organization_id=? and user_id=?", inv.OrganizationID, user.ID); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "update organization_members set login_disabled=false, role=?, updated_at=now() where organization_id=? and user_id=? and login_disabled", inv.Role, inv.OrganizationID, user.ID); err != nil {
			return err
		}
		if _, err := spanley.AddMemberToOrganization(ctx, inv.Organization, user, inv.Role, nil, nil, nil); err != nil {
			return err
		}
		if inv.TeamID != nil {
			if _, err := db.Exec(ctx, "insert into team_members(organization_id,team_id,user_id,role,created_at,updated_at) values(?,?,?,'member',now(),now()) on conflict do nothing", inv.OrganizationID, *inv.TeamID, user.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, spent) {
		return web.Abort(http.StatusGone)
	}
	if err != nil {
		return web.Fail(err)
	}
	if creating {
		if err := auth.Login(r, user, true); err != nil {
			return web.Fail(err)
		}
	}
	spanley.RecordAudit(r, inv.OrganizationID, &user.ID, nil, "invite.accepted", "organization_invitation", strconv.FormatInt(inv.ID, 10), map[string]any{"email": inv.Email, "role": inv.Role}, r.IP())
	inertia.Flash(r, "status", fmt.Sprintf("Welcome to %s!", inv.Organization.Name))
	return web.RedirectRoute("dashboard")
}

type UpdateMemberForm struct {
	Role       string `json:"role"`
	Department string `json:"department"`
	Title      string `json:"title"`
}

func (f *UpdateMemberForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Role, rule.Required, rule.In(models.RoleOwner, models.RoleAdmin, models.RoleMember, models.RoleViewer)),
	)
}

func UpdateMember(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, actor, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !actor.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	id, err := r.PathInt("member")
	if err != nil {
		return web.Fail(err)
	}

	target, err := model.Query[models.OrganizationMember]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	form, err := r.Validate[UpdateMemberForm]()
	if err != nil {
		return web.Fail(err)
	}

	if target.LoginDisabled && form.Role != target.Role {
		return web.Invalid("role", "Invite this member to give them access and a role.")
	}
	if target.UserID == actor.UserID && form.Role != actor.Role ||
		(actor.Role != models.RoleOwner && (target.Role == models.RoleOwner || form.Role == models.RoleOwner)) {
		return web.Abort(http.StatusForbidden)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := lockMemberships(ctx, actor, &target); err != nil {
			return err
		}
		_, err := db.Table("organization_members").WhereEq("id", target.ID).Update(ctx, db.Values{
			"role":       form.Role,
			"department": nullIfEmpty(form.Department),
			"title":      nullIfEmpty(form.Title),
		})
		return err
	})
	if errors.Is(err, errMembershipChanged) {
		return web.Abort(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "Member role updated.")
	return web.Back()
}

var errMembershipChanged = errors.New("membership changed during request")

// Recheck both roles under ordered row locks so two owners cannot
// simultaneously demote or remove each other and orphan the workspace.
func lockMemberships(ctx context.Context, actor, target *models.OrganizationMember) error {
	rows, err := db.Select[struct {
		ID   int64
		Role string
	}](ctx, `select id,role from organization_members
	where organization_id=? and id in (?,?) order by id for update`, actor.OrganizationID, actor.ID, target.ID)
	if err != nil {
		return err
	}
	seenActor, seenTarget := false, false
	for _, row := range rows {
		if row.ID == actor.ID && row.Role == actor.Role {
			seenActor = true
		}
		if row.ID == target.ID && row.Role == target.Role {
			seenTarget = true
		}
	}
	if !seenActor || !seenTarget {
		return errMembershipChanged
	}
	return nil
}

func RemoveMember(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, actor, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !actor.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	id, err := r.PathInt("member")
	if err != nil {
		return web.Fail(err)
	}

	target, err := model.Query[models.OrganizationMember]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	if target.Role == models.RoleOwner && actor.Role != models.RoleOwner {
		return web.Abort(http.StatusForbidden)
	}
	if target.UserID == user.ID {
		inertia.Flash(r, "error", "You cannot remove yourself from the organization.")
		return web.Back()
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		if err := lockMemberships(ctx, actor, &target); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "insert into organization_removals(organization_id,user_id) values(?,?) on conflict do nothing", org.ID, target.UserID); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "update devices set status='revoked' where organization_id=? and user_id=?", org.ID, target.UserID); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "delete from organization_invitations where organization_id=? and email=(select email from users where id=?) and accepted_at is null", org.ID, target.UserID); err != nil {
			return err
		}
		return model.Delete(ctx, &target)
	})
	if errors.Is(err, errMembershipChanged) {
		return web.Abort(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "Member removed from organization.")
	return web.Back()
}

type CreateTeamForm struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (f *CreateTeamForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Description, rule.Max(500)),
	)
}

func CreateTeam(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, actor, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !actor.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[CreateTeamForm]()
	if err != nil {
		return web.Fail(err)
	}

	t := models.Team{
		OrganizationID: org.ID,
		Name:           form.Name,
		Slug:           spanley.Slugify(form.Name),
		Description:    nullIfEmpty(form.Description),
	}
	if err := model.Create(r, &t); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", fmt.Sprintf("Team %s created.", t.Name))
	return web.Back()
}

func DeleteTeam(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, actor, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !actor.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	id, err := r.PathInt("team")
	if err != nil {
		return web.Fail(err)
	}

	t, err := model.Query[models.Team]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	if err := model.Delete(r, &t); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Team deleted.")
	return web.Back()
}

type TeamMemberForm struct {
	UserID int64  `json:"user_id"`
	Role   string `json:"role"`
}

func AddTeamMember(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, actor, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !actor.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}

	teamID, err := r.PathInt("team")
	if err != nil {
		return web.Fail(err)
	}
	if _, err := model.Query[models.Team]().WhereEq("id", teamID).WhereEq("organization_id", org.ID).First(r); err != nil {
		return web.Abort(http.StatusNotFound)
	}

	form, err := r.Bind[TeamMemberForm]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := model.Query[models.OrganizationMember]().WhereEq("organization_id", org.ID).WhereEq("user_id", form.UserID).First(r); err != nil {
		return web.Abort(http.StatusNotFound)
	}
	role := form.Role
	if role != "lead" {
		role = "member"
	}

	exists, _ := model.Query[models.TeamMember]().
		WhereEq("team_id", teamID).
		WhereEq("user_id", form.UserID).
		Exists(r)
	if !exists {
		if err := model.Create(r, &models.TeamMember{OrganizationID: org.ID,
			TeamID: teamID,
			UserID: form.UserID,
			Role:   role,
		}); err != nil {
			return web.Fail(err)
		}
	}

	inertia.Flash(r, "status", "Member added to team.")
	return web.Back()
}

// RemoveTeamMember takes someone out of a team. Sessions already recorded for the team stay with it.
func RemoveTeamMember(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, actor, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !actor.IsAdmin() && !user.IsSuperAdmin {
		return web.Abort(http.StatusForbidden)
	}
	teamID, err := r.PathInt("team")
	if err != nil {
		return web.Fail(err)
	}
	userID, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}

	// Google Workspace would add a synced member straight back.
	removed, err := db.Exec(r, "delete from team_members where organization_id = ? and team_id = ? and user_id = ? and not directory_managed",
		org.ID, teamID, userID)
	if err != nil {
		return web.Fail(err)
	}
	if n, err := removed.RowsAffected(); err != nil {
		return web.Fail(err)
	} else if n == 0 {
		return web.Abort(http.StatusNotFound)
	}

	inertia.Flash(r, "status", "Member removed from team.")
	return web.Back()
}

func nullIfEmpty(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
