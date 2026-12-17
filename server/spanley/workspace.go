package spanley

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"

	"app/models"
)

type directoryUser struct {
	ID            string `json:"id"`
	Email         string `json:"primaryEmail"`
	Suspended     bool
	Name          struct{ FullName string }
	Organizations []struct{ Department, Title string }
}

type directoryGroup struct {
	ID, Name, Description string
	Members               []string
}
type directoryPage struct {
	NextPageToken string
	Users         []directoryUser
	Groups        []directoryGroup
	Members       []struct{ Email, Type, Status string }
}

func directoryPages(ctx context.Context, token, path string, query url.Values, consume func(directoryPage)) error {
	seen := map[string]bool{}
	for {
		endpoint := "https://admin.googleapis.com/admin/directory/v1/" + path + "?" + query.Encode()
		resp, err := httpclient.Token(token).AcceptJSON().Get(ctx, endpoint)
		if err != nil {
			return fmt.Errorf("directory %s request failed: %w", path, err)
		}
		if !resp.Successful() {
			return fmt.Errorf("directory %s returned HTTP %d", path, resp.Status)
		}
		var page directoryPage
		if err := json.Unmarshal([]byte(resp.Text()), &page); err != nil {
			return fmt.Errorf("invalid directory page: %w", err)
		}
		consume(page)
		next := page.NextPageToken
		if next == "" {
			return nil
		}
		if seen[next] {
			return errors.New("repeated directory page token")
		}
		seen[next] = true
		query.Set("pageToken", next)
	}
}

// Fetch every requested page before changing membership. A failed member
// lookup must never be interpreted as an empty group.
func fetchGoogleDirectory(ctx context.Context, conn *models.GoogleWorkspaceConnection, token string) ([]directoryUser, []directoryGroup, error) {
	var users []directoryUser
	var groups []directoryGroup
	if conn.AutoProvisionUsers {
		err := directoryPages(ctx, token, "users", url.Values{"domain": {conn.Domain}, "maxResults": {"500"}}, func(p directoryPage) { users = append(users, p.Users...) })
		if err != nil {
			return nil, nil, err
		}
	}
	if conn.AutoSyncGroups {
		err := directoryPages(ctx, token, "groups", url.Values{"domain": {conn.Domain}, "maxResults": {"200"}}, func(p directoryPage) { groups = append(groups, p.Groups...) })
		if err != nil {
			return nil, nil, err
		}
		for i := range groups {
			g := &groups[i]
			if g.ID == "" {
				return nil, nil, errors.New("missing group ID")
			}
			err := directoryPages(ctx, token, "groups/"+url.PathEscape(g.ID)+"/members", url.Values{"maxResults": {"200"}}, func(p directoryPage) {
				for _, m := range p.Members {
					if m.Type == "USER" && (m.Status == "" || m.Status == "ACTIVE") {
						g.Members = append(g.Members, strings.ToLower(m.Email))
					}
				}
			})
			if err != nil {
				return nil, nil, err
			}
		}
	}
	return users, groups, nil
}

func SyncGoogleWorkspace(ctx context.Context, org *models.Organization, conn *models.GoogleWorkspaceConnection, accessToken string, demoMode bool) (models.GoogleSyncSummary, error) {
	var summary models.GoogleSyncSummary
	if conn.OrganizationID != org.ID {
		return summary, errors.New("invalid workspace connection")
	}
	if demoMode {
		summary.Mode = "directory_preview"
		if conn.AutoProvisionUsers {
			summary.Warnings = append(summary.Warnings, "New employees would join as "+conn.DefaultRole+".")
		}
		if conn.AutoSyncGroups {
			summary.Warnings = append(summary.Warnings, "Direct group memberships would sync into teams.")
		}
		summary.Warnings = append(summary.Warnings, "No directory data was fetched or changed.")
		return summary, nil
	}
	if strings.TrimSpace(accessToken) == "" {
		return summary, errors.New("Admin SDK access token required")
	}
	summary.Mode = "google_admin_api"
	users, groups, err := fetchGoogleDirectory(ctx, conn, accessToken)
	if err == nil {
		err = db.Transaction(ctx, func(tx context.Context) error {
			if _, err := db.Exec(tx, "select id from google_workspace_connections where id=? for update", conn.ID); err != nil {
				return err
			}
			for _, u := range users {
				if u.Suspended || u.ID == "" || !strings.HasSuffix(strings.ToLower(u.Email), "@"+conn.Domain) {
					continue
				}
				if err := importUser(tx, conn, u, &summary); err != nil {
					return err
				}
			}
			for _, g := range groups {
				if err := importGroup(tx, org.ID, g, &summary); err != nil {
					return err
				}
			}
			_, err := db.Table("google_workspace_connections").WhereEq("id", conn.ID).Update(tx, db.Values{
				"sync_status": "synced", "last_synced_at": time.Now().UTC(), "last_sync_summary": db.NewJSON(summary), "last_error": nil})
			return err
		})
	}
	if err != nil {
		_, _ = db.Table("google_workspace_connections").WhereEq("id", conn.ID).Update(ctx, db.Values{"sync_status": "error", "last_error": "Directory import failed. Check access and retry."})
	}
	return summary, err
}

func importUser(ctx context.Context, conn *models.GoogleWorkspaceConnection, u directoryUser, summary *models.GoogleSyncSummary) error {
	email := strings.ToLower(strings.TrimSpace(u.Email))
	orgID := conn.OrganizationID
	user, err := model.Query[models.User]().WhereEq("email", email).First(ctx)
	if db.IsNotFound(err) {
		user = models.User{Name: u.Name.FullName, Email: email, CurrentOrganizationID: &orgID}
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
		summary.UsersImported++
	} else if err != nil {
		return err
	} else {
		if user.Password != nil && user.EmailVerifiedAt == nil {
			summary.Warnings = append(summary.Warnings, "Skipped an unverified password account.")
			return nil
		}
		summary.UsersUpdated++
	}
	var dept, title string
	if len(u.Organizations) > 0 {
		dept = u.Organizations[0].Department
		title = u.Organizations[0].Title
	}
	role := conn.DefaultRole
	if role == "" {
		role = models.RoleMember
	}
	// Do not switch the active workspace of an already signed-in employee.
	_, err = db.Exec(ctx, `insert into organization_members(organization_id,user_id,role,department,title,external_id,joined_at,created_at,updated_at)
 select ?::bigint,?::bigint,?,?,?,?,now(),now(),now()
 where not exists(select 1 from organization_removals where organization_id=? and user_id=?)
 on conflict (organization_id,user_id) do update set department=excluded.department,title=excluded.title,external_id=excluded.external_id,updated_at=now()`,
		orgID, user.ID, role, dept, title, u.ID, orgID, user.ID)
	return err
}

func importGroup(ctx context.Context, orgID int64, g directoryGroup, summary *models.GoogleSyncSummary) error {
	team, err := model.Query[models.Team]().WhereEq("organization_id", orgID).WhereEq("external_id", g.ID).First(ctx)
	if db.IsNotFound(err) {
		team = models.Team{OrganizationID: orgID, Name: g.Name, ExternalID: &g.ID, Slug: Slugify(g.Name) + "-" + Slugify(g.ID), Description: &g.Description}
		if err := model.Create(ctx, &team); err != nil {
			return err
		}
		summary.GroupsImported++
	} else if err != nil {
		return err
	} else {
		if _, err := db.Table("teams").WhereEq("id", team.ID).Update(ctx, db.Values{"name": g.Name, "description": g.Description}); err != nil {
			return err
		}
		summary.GroupsUpdated++
	}
	if _, err := db.Exec(ctx, "delete from team_members where team_id=? and directory_managed", team.ID); err != nil {
		return err
	}
	if len(g.Members) == 0 {
		return nil
	}
	emails, err := json.Marshal(g.Members)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `insert into team_members(organization_id,team_id,user_id,role,directory_managed,created_at,updated_at)
 select om.organization_id,?,om.user_id,'member',true,now(),now() from organization_members om join users u on u.id=om.user_id
 where om.organization_id=? and lower(u.email) in (select jsonb_array_elements_text(?::jsonb))
 on conflict do nothing`, team.ID, orgID, string(emails))
	return err
}
