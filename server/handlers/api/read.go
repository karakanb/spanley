package apihandler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/handlers/analytics"
	"app/models"
	"app/services"
	"app/spanley"
)

const (
	defaultPage = 100
	maxPage     = 500
)

// Session is a session as API clients see it. Its field names are a public contract, unlike the page's props.
type Session struct {
	ID               int64      `json:"id"`
	Agent            string     `json:"agent"`
	SessionID        string     `json:"session_id"`
	Title            string     `json:"title"`
	Summary          *string    `json:"summary"`
	Outcome          *string    `json:"outcome"`
	UserID           *int64     `json:"user_id"`
	UserEmail        *string    `json:"user_email"`
	TeamID           *int64     `json:"team_id"`
	DeviceID         *int64     `json:"device_id"`
	Device           *string    `json:"device"`
	Project          *string    `json:"project"`
	GitRepo          *string    `json:"git_repo"`
	GitBranch        *string    `json:"git_branch"`
	Model            *string    `json:"model"`
	Events           int64      `json:"events"`
	Turns            int64      `json:"turns"`
	ToolCalls        int64      `json:"tool_calls"`
	InputTokens      int64      `json:"input_tokens"`
	OutputTokens     int64      `json:"output_tokens"`
	CacheReadTokens  int64      `json:"cache_read_tokens"`
	CacheWriteTokens int64      `json:"cache_write_tokens"`
	CostUSD          float64    `json:"cost_usd"`
	StartedAt        time.Time  `json:"started_at"`
	LastActivityAt   time.Time  `json:"last_activity_at"`
	SummarizedAt     *time.Time `json:"summarized_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

var sessionSQL = `select s.id, s.agent_type as agent, s.external_session_id as session_id,
	coalesce(nullif(s.summary_title, ''), nullif(s.title, ''), s.external_session_id) as title, s.summary, s.summary_outcome as outcome,
	s.user_id, u.email as user_email, ` + spanley.SessionTeam("s") + ` as team_id, s.device_id, d.name as device, s.project_name as project, s.git_repo, s.git_branch,
	s.model_name as model, s.event_count as events, s.turn_count as turns, s.tool_call_count as tool_calls, s.input_tokens, s.output_tokens,
	s.cache_read_tokens, s.cache_write_tokens, s.estimated_cost_usd::float8 as cost_usd, s.started_at, s.last_activity_at, s.summarized_at, s.updated_at
	from trace_sessions s left join users u on u.id = s.user_id left join devices d on d.id = s.device_id
	where s.organization_id = ?`

type sessionsQuery struct {
	After        int64  `json:"after"`
	Limit        int    `json:"limit"`
	UpdatedSince string `json:"updated_since"`
	From         string `json:"from"`
	To           string `json:"to"`
	Agent        string `json:"agent"`
	UserID       string `json:"user_id"`
	TeamID       string `json:"team_id"`
	DeviceID     string `json:"device_id"`
	Project      string `json:"project"`
	Branch       string `json:"branch"`
	Model        string `json:"model"`
	Tool         string `json:"tool"`
}

func badRequest(message string) *web.Response {
	return web.JSON(map[string]string{"message": message}).WithStatus(http.StatusBadRequest)
}

func tokenOrganization(r *web.Request) (*models.Organization, *web.Response) {
	org, err := spanley.TokenOrganization(r)
	if errors.Is(err, spanley.ErrNoOrganization) {
		return nil, web.JSON(map[string]string{"message": "This token's owner no longer has access to its organization."}).WithStatus(http.StatusForbidden)
	}
	if err != nil {
		return nil, web.Fail(err)
	}
	return org, nil
}

func pageLimit(limit int) int {
	if limit <= 0 {
		return defaultPage
	}
	return min(limit, maxPage)
}

// Me describes the token, so a client can check it works before a first sync.
func Me(r *web.Request) *web.Response {
	org, failed := tokenOrganization(r)
	if failed != nil {
		return failed
	}
	user, token := models.CurrentUser(r), auth.CurrentToken(r)
	return web.JSON(map[string]any{
		"user":         map[string]any{"id": user.ID, "name": user.Name, "email": user.Email},
		"organization": map[string]any{"id": org.ID, "name": org.Name},
		"token":        map[string]any{"name": token.Name, "scopes": token.Scopes, "expires_at": token.ExpiresAt},
	})
}

// ListSessions pages through sessions by ID, so a sync that runs while devices upload never skips or repeats one.
func ListSessions(r *web.Request) *web.Response {
	org, failed := tokenOrganization(r)
	if failed != nil {
		return failed
	}
	q, err := r.Query[sessionsQuery]()
	if err != nil {
		return web.Fail(err)
	}
	where, filterArgs := spanley.SessionFilter{
		Agent: q.Agent, DeviceID: q.DeviceID, UserID: q.UserID, TeamID: q.TeamID, Project: q.Project, Branch: q.Branch, Model: q.Model, Tool: q.Tool,
	}.SessionConditions("s")
	sql, args := sessionSQL+" and s.id > ? and "+where, append([]any{org.ID, q.After}, filterArgs...)
	if v := strings.TrimSpace(q.UpdatedSince); v != "" {
		since, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return badRequest("updated_since must be an RFC 3339 time, such as 2026-01-31T09:00:00Z.")
		}
		sql, args = sql+" and s.updated_at >= ?", append(args, since.UTC())
	}
	for _, bound := range []struct {
		name, value, sql string
		days             int
	}{{"from", q.From, " and s.last_activity_at >= ?", 0}, {"to", q.To, " and s.last_activity_at < ?", 1}} {
		if v := strings.TrimSpace(bound.value); v != "" {
			day, err := time.Parse(time.DateOnly, v)
			if err != nil {
				return badRequest(bound.name + " must be a date, such as 2026-01-31.")
			}
			sql, args = sql+bound.sql, append(args, day.AddDate(0, 0, bound.days))
		}
	}
	limit := pageLimit(q.Limit)
	rows, err := db.Select[Session](r, sql+" order by s.id limit ?", append(args, limit+1)...)
	if err != nil {
		return web.Fail(err)
	}
	var next *int64
	if len(rows) > limit {
		rows = rows[:limit]
		next = &rows[limit-1].ID
	}
	return web.JSON(map[string]any{"data": rows, "next_after": next})
}

func ShowSession(r *web.Request) *web.Response {
	org, failed := tokenOrganization(r)
	if failed != nil {
		return failed
	}
	id, err := r.PathInt("session")
	if err != nil {
		return web.Fail(err)
	}
	rows, err := db.Select[Session](r, sessionSQL+" and s.id = ?", org.ID, id)
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) == 0 {
		return web.Abort(http.StatusNotFound)
	}
	return web.JSON(map[string]any{"data": rows[0]})
}

// SessionEvent is one entry of a conversation, with the agent's own record of it as the payload.
type SessionEvent struct {
	ID         int64     `json:"id"`
	Sequence   int64     `json:"sequence"`
	Type       string    `json:"type"`
	Role       *string   `json:"role"`
	Model      *string   `json:"model"`
	Tool       *string   `json:"tool"`
	Preview    *string   `json:"preview"`
	OccurredAt time.Time `json:"occurred_at"`
	Payload    any       `json:"payload"`
}

// ListSessionEvents returns a session's conversation. A page also ends once its payloads reach the size budget,
// so it can hold fewer events than the limit.
func ListSessionEvents(r *web.Request) *web.Response {
	org, failed := tokenOrganization(r)
	if failed != nil {
		return failed
	}
	id, err := r.PathInt("session")
	if err != nil {
		return web.Fail(err)
	}
	q, err := r.Query[struct {
		After int64 `json:"after"`
		Limit int   `json:"limit"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if exists, err := model.Query[models.TraceSession]().WhereEq("id", id).WhereEq("organization_id", org.ID).Exists(r); err != nil {
		return web.Fail(err)
	} else if !exists {
		return web.Abort(http.StatusNotFound)
	}
	limit := pageLimit(q.Limit)
	refs, err := db.Select[spanley.EventRef](r, "select id, raw_bytes from trace_events where trace_session_id = ? and organization_id = ? and id > ? order by id limit ?", id, org.ID, q.After, limit+1)
	if err != nil {
		return web.Fail(err)
	}
	var ids []int64
	var size int64
	for _, ref := range refs {
		if len(ids) == limit || len(ids) > 0 && size+ref.RawBytes > spanley.EventPageBytes {
			break
		}
		ids = append(ids, ref.ID)
		size += ref.RawBytes
	}
	events := []SessionEvent{}
	var next *int64
	if len(ids) > 0 {
		if len(ids) < len(refs) {
			next = &ids[len(ids)-1]
		}
		rows, err := model.Query[models.TraceEvent]().WhereEq("trace_session_id", id).WhereEq("organization_id", org.ID).WhereIn("id", ids).OrderBy("id").Get(r)
		if err != nil {
			return web.Fail(err)
		}
		store := services.From(r).TraceStore
		for i := range rows {
			ev := &rows[i]
			payload, err := store.LoadPayload(r, ev)
			if err != nil {
				return web.JSON(map[string]string{"message": "Trace payload temporarily unavailable."}).WithStatus(http.StatusServiceUnavailable)
			}
			events = append(events, SessionEvent{
				ID: ev.ID, Sequence: ev.Sequence, Type: ev.EventType, Role: ev.Role, Model: ev.Model, Tool: ev.ToolName,
				Preview: ev.ContentPreview, OccurredAt: ev.OccurredAt, Payload: payload,
			})
		}
	}
	return web.JSON(map[string]any{"data": events, "next_after": next})
}

// Usage returns daily totals, split by the requested attributes.
func Usage(r *web.Request) *web.Response {
	org, failed := tokenOrganization(r)
	if failed != nil {
		return failed
	}
	q, err := r.Query[analytics.DailyQuery]()
	if err != nil {
		return web.Fail(err)
	}
	report, err := analytics.Daily(r, org, q)
	if invalid, ok := errors.AsType[analytics.InvalidQueryError](err); ok {
		return badRequest(invalid.Error())
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(report)
}
