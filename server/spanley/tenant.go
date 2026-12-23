package spanley

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/telemetry"
)

var ErrNoOrganization = errors.New("user does not belong to any organization")

type OrgMembership struct {
	Organization models.Organization `json:"organization"`
	Role         string              `json:"role"`
}

func UserOrganizations(ctx context.Context, userID int64) ([]OrgMembership, error) {
	members, err := model.Query[models.OrganizationMember]().
		WhereEq("user_id", userID).
		WhereEq("login_disabled", false).
		With("organization").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]OrgMembership, 0, len(members))
	for _, m := range members {
		if m.Organization != nil {
			out = append(out, OrgMembership{
				Organization: *m.Organization,
				Role:         m.Role,
			})
		}
	}
	return out, nil
}

// ActiveOrganization resolves the user's current organization and role, repairing stale selections if needed.
func ActiveOrganization(ctx context.Context, user *models.User) (*models.Organization, *models.OrganizationMember, error) {
	if user == nil {
		return nil, nil, ErrNoOrganization
	}

	if user.CurrentOrganizationID != nil {
		member, err := model.Query[models.OrganizationMember]().
			WhereEq("user_id", user.ID).
			WhereEq("organization_id", *user.CurrentOrganizationID).
			WhereEq("login_disabled", false).
			With("organization").
			First(ctx)
		if err != nil && !db.IsNotFound(err) {
			return nil, nil, err
		}
		if err == nil && member.Organization != nil {
			return member.Organization, &member, nil
		}
	}

	member, err := model.Query[models.OrganizationMember]().
		WhereEq("user_id", user.ID).
		WhereEq("login_disabled", false).
		With("organization").
		OrderBy("id").
		First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, nil, err
	}
	if err != nil || member.Organization == nil {
		return nil, nil, ErrNoOrganization
	}

	_, _ = db.Table("users").WhereEq("id", user.ID).Update(ctx, db.Values{
		"current_organization_id": member.OrganizationID,
	})
	user.CurrentOrganizationID = &member.OrganizationID

	return member.Organization, &member, nil
}

func CreateOrganizationForUser(ctx context.Context, user *models.User, name string, domain *string) (*models.Organization, error) {
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("%s’s Workspace", user.Name)
	}
	baseSlug := Slugify(name)
	slug := baseSlug
	for i := 1; i <= 20; i++ {
		exists, err := model.Query[models.Organization]().WhereEq("slug", slug).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if !exists {
			break
		}
		suffix, _ := GenerateHex(2)
		slug = fmt.Sprintf("%s-%s", baseSlug, suffix)
	}

	org := models.Organization{
		Name:               name,
		Slug:               slug,
		Domain:             domain,
		Plan:               "self_hosted",
		TraceStorageDriver: models.StorageDriverDatabase,
		RetentionDays:      90,
		Settings:           db.NewJSON(models.DefaultOrgSettings()),
	}
	if err := model.Create(ctx, &org); err != nil {
		return nil, err
	}

	if _, err := AddMemberToOrganization(ctx, &org, user, models.RoleOwner, nil, nil, nil); err != nil {
		return nil, err
	}

	return &org, nil
}

func AddMemberToOrganization(
	ctx context.Context,
	org *models.Organization,
	user *models.User,
	role string,
	department, title, externalID *string,
) (*models.Organization, error) {
	exists, err := model.Query[models.OrganizationMember]().
		WhereEq("organization_id", org.ID).
		WhereEq("user_id", user.ID).
		Exists(ctx)
	if err != nil {
		return nil, err
	}

	if !exists {
		member := models.OrganizationMember{
			OrganizationID: org.ID,
			UserID:         user.ID,
			Role:           role,
			Department:     department,
			Title:          title,
			ExternalID:     externalID,
			JoinedAt:       time.Now().UTC(),
		}
		if err := model.Create(ctx, &member); err != nil {
			return nil, err
		}
	}

	_, err = db.Table("users").WhereEq("id", user.ID).Update(ctx, db.Values{
		"current_organization_id": org.ID,
	})
	if err != nil {
		return nil, err
	}
	user.CurrentOrganizationID = &org.ID

	return org, nil
}

func RecordAudit(
	ctx context.Context,
	orgID int64,
	actorUserID *int64,
	actorDeviceID *int64,
	action string,
	targetType string,
	targetID string,
	metadata map[string]any,
	ip string,
) {
	if metadata == nil {
		metadata = map[string]any{}
	}
	var tt, tid, ipPtr *string
	if targetType != "" {
		tt = &targetType
	}
	if targetID != "" {
		tid = &targetID
	}
	if ip != "" {
		ipPtr = &ip
	}

	entry := models.AuditLog{
		OrganizationID: orgID,
		ActorUserID:    actorUserID,
		ActorDeviceID:  actorDeviceID,
		Action:         action,
		TargetType:     tt,
		TargetID:       tid,
		Metadata:       db.NewJSON(metadata),
		IPAddress:      ipPtr,
	}
	_ = model.Create(ctx, &entry)
	telemetry.Track(action)
}
