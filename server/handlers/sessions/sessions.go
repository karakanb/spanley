package sessions

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/spanley"
)

// FilterQuery is shared by the list, bulk export and detail pages. List filters accept
// comma-separated values so several agents, projects, people or devices can be selected at once.
type FilterQuery struct {
	Search    string `json:"search"`
	Agent     string `json:"agent"`
	DeviceID  string `json:"device_id"`
	UserID    string `json:"user_id"`
	Project   string `json:"project"`
	Model     string `json:"model"`
	Storage   string `json:"storage"`
	From      string `json:"from"`
	To        string `json:"to"`
	Sort      string `json:"sort"`
	Dir       string `json:"dir"`
	Page      int    `json:"page"`
	PerPage   int    `json:"per_page"`
	EventType string `json:"event_type"`
	Format    string `json:"format"`
}

// sortExpressions whitelists sortable columns; keys are what the UI sends as `sort`.
var sortExpressions = map[string]string{
	"last_activity": "last_activity_at",
	"started":       "started_at",
	"title":         "title",
	"agent":         "agent_type",
	"project":       "project_name",
	"branch":        "git_branch",
	"model":         "model_name",
	"events":        "event_count",
	"tools":         "tool_call_count",
	"turns":         "turn_count",
	"tokens":        "(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens)",
	"cost":          "estimated_cost_usd",
	"size":          "raw_bytes",
	"duration":      "(last_activity_at - started_at)",
}

var allowedPerPage = map[int]bool{25: true, 50: true, 100: true, 200: true}

func applySort(q *model.Builder[models.TraceSession], filters FilterQuery) *model.Builder[models.TraceSession] {
	expr, ok := sortExpressions[filters.Sort]
	if !ok {
		expr = sortExpressions["last_activity"]
	}
	dir := "desc"
	if strings.EqualFold(filters.Dir, "asc") {
		dir = "asc"
	}
	return q.OrderByRaw(fmt.Sprintf("%s %s nulls last", expr, dir)).OrderByDesc("id")
}

func splitList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if p := strings.TrimSpace(part); p != "" && p != "all" {
			out = append(out, p)
		}
	}
	return out
}

func splitIDs(v string) []int64 {
	var out []int64
	for _, part := range splitList(v) {
		if id, err := strconv.ParseInt(part, 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}

	filters, err := r.Query[FilterQuery]()
	if err != nil {
		return web.Fail(err)
	}
	if filters.Page < 1 {
		filters.Page = 1
	}

	q := buildFilteredSessionQuery(org.ID, filters)
	total, err := q.Count(r)
	if err != nil {
		return web.Fail(err)
	}

	perPage := filters.PerPage
	if !allowedPerPage[perPage] {
		perPage = 25
	}
	offset := (filters.Page - 1) * perPage

	rows, err := applySort(q, filters).With("user", "device", "team").Limit(perPage).Offset(offset).Get(r)
	if err != nil {
		return web.Fail(err)
	}

	devices, err := model.Query[models.Device]().
		WhereEq("organization_id", org.ID).
		OrderBy("name").
		Get(r)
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

	type projOpt struct {
		ProjectName string `json:"project_name"`
	}
	projects, err := db.Select[projOpt](r, `
		select distinct project_name
		from trace_sessions
		where organization_id = ? and project_name is not null and project_name <> ''
		order by project_name asc
		limit 200
	`, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	type modelOpt struct {
		ModelName string `json:"model_name"`
	}
	modelNames, err := db.Select[modelOpt](r, `
		select distinct model_name
		from trace_sessions
		where organization_id = ? and model_name is not null and model_name <> ''
		order by model_name asc
		limit 200
	`, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	totalPages := (total + perPage - 1) / perPage
	if totalPages < 1 {
		totalPages = 1
	}

	return inertia.Render("Sessions/Index", inertia.Props{
		"sessions": rows,
		"pagination": map[string]any{
			"page":        filters.Page,
			"per_page":    perPage,
			"total":       total,
			"total_pages": totalPages,
		},
		"filters":  filters,
		"devices":  devices,
		"members":  members,
		"projects": projects,
		"models":   modelNames,
	})
}

type HydratedEvent struct {
	models.TraceEvent
	ResolvedPayload json.RawMessage `json:"resolved_payload"`
}

func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}

	id, err := r.PathInt("session")
	if err != nil {
		return web.Fail(err)
	}

	session, err := model.Query[models.TraceSession]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		With("user", "device", "team").
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	svc := services.From(r)

	type typeCount struct {
		EventType string `json:"event_type"`
		Count     int64  `json:"count"`
	}
	typeCounts, err := db.Select[typeCount](r, `
		select event_type, count(*)::bigint as count
		from trace_events
		where trace_session_id = ? and organization_id = ?
		group by event_type
		order by count desc
	`, session.ID, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Sessions/Show", inertia.Props{
		"session":    session,
		"typeCounts": typeCounts,
		"s3Bucket":   svc.S3Bucket,
	})
}

func Export(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}

	id, err := r.PathInt("session")
	if err != nil {
		return web.Fail(err)
	}

	session, err := model.Query[models.TraceSession]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		With("user", "device").
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	// Load only identifiers and sizes up front so each page can respect a byte budget.
	refs, err := db.Select[spanley.EventRef](r, `
		select id, raw_bytes from trace_events
		where trace_session_id = ? and organization_id = ?
		order by sequence, id
	`, session.ID, org.ID)
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	filters, err := r.Query[FilterQuery]()
	if err != nil {
		return web.Fail(err)
	}
	format := strings.ToLower(strings.TrimSpace(filters.Format))
	if format == "" {
		format = "json"
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "session.exported", "trace_session", strconv.FormatInt(session.ID, 10), map[string]any{
		"format": format,
		"events": len(refs),
	}, r.IP())

	baseName := fmt.Sprintf("spanley-%s-%d", session.AgentType, session.ID)
	each := func(fn func(ev *models.TraceEvent) error) error {
		return eachEvent(r, org.ID, session.ID, refs, fn)
	}
	payloadOf := func(ev *models.TraceEvent) (json.RawMessage, error) {
		return svc.TraceStore.LoadPayload(r, ev)
	}

	switch format {
	case "jsonl":
		return web.StreamDownload(baseName+".jsonl", func(w io.Writer) error {
			return each(func(ev *models.TraceEvent) error {
				payload, err := payloadOf(ev)
				if err != nil {
					return err
				}
				line := bytes.TrimSpace(payload)
				if len(line) == 0 {
					if line, err = json.Marshal(ev); err != nil {
						return err
					}
				}
				if _, err := w.Write(line); err != nil {
					return err
				}
				_, err = w.Write([]byte{'\n'})
				return err
			})
		}).WithHeader("Content-Type", "application/x-ndjson")

	case "markdown", "md":
		return web.StreamDownload(baseName+".md", func(w io.Writer) error {
			title := session.ExternalSessionID
			if session.Title != nil && *session.Title != "" {
				title = *session.Title
			}
			bw := bufio.NewWriter(w)
			fmt.Fprintf(bw, "# %s\n\n", title)
			fmt.Fprintf(bw, "- **Agent**: `%s`\n", session.AgentType)
			fmt.Fprintf(bw, "- **Session ID**: `%s`\n", session.ExternalSessionID)
			fmt.Fprintf(bw, "- **Source Path**: `%s`\n", session.SourcePath)
			if session.WorkingDirectory != nil {
				fmt.Fprintf(bw, "- **Working Directory**: `%s`\n", *session.WorkingDirectory)
			}
			if session.GitBranch != nil {
				fmt.Fprintf(bw, "- **Git Branch**: `%s`\n", *session.GitBranch)
			}
			if session.ModelName != nil {
				fmt.Fprintf(bw, "- **Model**: `%s`\n", *session.ModelName)
			}
			fmt.Fprintf(bw, "- **Tokens**: %d input / %d output / %d cache read\n", session.InputTokens, session.OutputTokens, session.CacheReadTokens)
			fmt.Fprintf(bw, "- **Estimated Cost**: $%s\n\n---\n\n", session.EstimatedCostUSD.String())

			err := each(func(ev *models.TraceEvent) error {
				role := ev.EventType
				if ev.Role != nil && *ev.Role != "" {
					role = *ev.Role
				}
				fmt.Fprintf(bw, "### #%d [%s] — %s\n", ev.Sequence, role, ev.OccurredAt.Format("2006-01-02 15:04:05 UTC"))
				if ev.ToolName != nil && *ev.ToolName != "" {
					fmt.Fprintf(bw, "**Tool**: `%s`\n\n", *ev.ToolName)
				}
				if ev.ContentPreview != nil && *ev.ContentPreview != "" {
					bw.WriteString(*ev.ContentPreview)
					bw.WriteString("\n\n")
				}
				return nil
			})
			if err != nil {
				return err
			}
			return bw.Flush()
		}).WithHeader("Content-Type", "text/markdown; charset=utf-8")

	case "csv":
		return web.StreamDownload(baseName+".csv", func(w io.Writer) error {
			cw := csv.NewWriter(w)
			if err := cw.Write([]string{"sequence", "event_type", "role", "model", "tool_name", "input_tokens", "output_tokens", "cache_read_tokens", "source_offset", "occurred_at", "content_preview"}); err != nil {
				return err
			}
			err := each(func(ev *models.TraceEvent) error {
				return writeCSV(cw, []string{
					strconv.FormatInt(ev.Sequence, 10),
					ev.EventType,
					derefStr(ev.Role),
					derefStr(ev.Model),
					derefStr(ev.ToolName),
					strconv.FormatInt(ev.InputTokens, 10),
					strconv.FormatInt(ev.OutputTokens, 10),
					strconv.FormatInt(ev.CacheReadTokens, 10),
					strconv.FormatInt(ev.SourceOffset, 10),
					ev.OccurredAt.Format("2006-01-02T15:04:05Z"),
					derefStr(ev.ContentPreview),
				})
			})
			if err != nil {
				return err
			}
			cw.Flush()
			return cw.Error()
		})

	default:
		head, err := json.MarshalIndent(session, "  ", "  ")
		if err != nil {
			return web.Fail(err)
		}
		return web.StreamDownload(baseName+".json", func(w io.Writer) error {
			bw := bufio.NewWriter(w)
			bw.WriteString("{\n  \"session\": ")
			bw.Write(head)
			bw.WriteString(",\n  \"events\": [")
			first := true
			err := each(func(ev *models.TraceEvent) error {
				payload, err := payloadOf(ev)
				if err != nil {
					return err
				}
				b, err := json.MarshalIndent(HydratedEvent{TraceEvent: *ev, ResolvedPayload: payload}, "    ", "  ")
				if err != nil {
					return err
				}
				if !first {
					bw.WriteString(",")
				}
				first = false
				bw.WriteString("\n    ")
				_, err = bw.Write(b)
				return err
			})
			if err != nil {
				return err
			}
			if !first {
				bw.WriteString("\n  ")
			}
			bw.WriteString("]\n}\n")
			return bw.Flush()
		}).WithHeader("Content-Type", "application/json")
	}
}

// exportPage is how many events an export loads at a time.
const exportPage = 200

// eachEvent loads the events with the given ids a page at a time and passes them to fn in the ids' order.
func eachEvent(ctx context.Context, orgID, sessionID int64, refs []spanley.EventRef, fn func(ev *models.TraceEvent) error) error {
	for len(refs) > 0 {
		page := make([]int64, 0, min(exportPage, len(refs)))
		var size int64
		for _, ref := range refs {
			if len(page) == exportPage || len(page) > 0 && size+ref.RawBytes > spanley.EventPageBytes {
				break
			}
			page = append(page, ref.ID)
			size += ref.RawBytes
		}
		refs = refs[len(page):]
		events, err := model.Query[models.TraceEvent]().WhereEq("organization_id", orgID).WhereEq("trace_session_id", sessionID).WhereIn("id", page).Get(ctx)
		if err != nil {
			return err
		}
		byID := make(map[int64]*models.TraceEvent, len(events))
		for i := range events {
			byID[events[i].ID] = &events[i]
		}
		for _, id := range page {
			if ev, ok := byID[id]; ok {
				if err := fn(ev); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func BulkExport(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}

	filters, err := r.Query[FilterQuery]()
	if err != nil {
		return web.Fail(err)
	}
	// Freeze the filtered order before streaming. Offset pagination over a
	// changing last_activity_at can omit sessions or return them twice.
	ids, err := applySort(buildFilteredSessionQuery(org.ID, filters), filters).Pluck[int64](r, "id")
	if err != nil {
		return web.Fail(err)
	}
	format := "csv"
	if strings.EqualFold(strings.TrimSpace(filters.Format), "json") {
		format = "json"
	}
	spanley.RecordAudit(r, org.ID, &user.ID, nil, "sessions.exported", "organization", strconv.FormatInt(org.ID, 10), map[string]any{"format": format, "sessions": len(ids)}, r.IP())

	return web.StreamDownload("spanley-sessions."+format, func(w io.Writer) error {
		bw := bufio.NewWriter(w)
		cw := csv.NewWriter(bw)
		enc := json.NewEncoder(bw)
		if format == "json" {
			if err := bw.WriteByte('['); err != nil {
				return err
			}
		} else if err := cw.Write([]string{"id", "agent_type", "external_session_id", "title", "project", "git_branch", "model", "user_email", "device", "events", "turns", "tool_calls", "input_tokens", "output_tokens", "cost_usd", "storage_driver", "source_path", "last_activity_at"}); err != nil {
			return err
		}
		first := true
		for page := range slices.Chunk(ids, exportPage) {
			rows, err := model.Query[models.TraceSession]().WhereEq("organization_id", org.ID).WhereIn("id", page).With("user", "device").Get(r)
			if err != nil {
				return err
			}
			byID := make(map[int64]*models.TraceSession, len(rows))
			for i := range rows {
				byID[rows[i].ID] = &rows[i]
			}
			for _, id := range page {
				row := byID[id]
				if row == nil {
					continue
				} // deleted after the ID snapshot
				if format == "json" {
					if !first {
						if err := bw.WriteByte(','); err != nil {
							return err
						}
					}
					first = false
					if err := enc.Encode(row); err != nil {
						return err
					}
				} else if err := writeSessionCSV(cw, row); err != nil {
					return err
				}
			}
		}
		if format == "json" {
			if err := bw.WriteByte(']'); err != nil {
				return err
			}
		} else {
			cw.Flush()
			if err := cw.Error(); err != nil {
				return err
			}
		}
		return bw.Flush()
	})
}

func writeSessionCSV(w *csv.Writer, s *models.TraceSession) error {
	var email, device string
	if s.User != nil {
		email = s.User.Email
	}
	if s.Device != nil {
		device = s.Device.Hostname
	}
	return writeCSV(w, []string{
		strconv.FormatInt(s.ID, 10), s.AgentType, s.ExternalSessionID, derefStr(s.Title), derefStr(s.ProjectName),
		derefStr(s.GitBranch), derefStr(s.ModelName), email, device, strconv.FormatInt(s.EventCount, 10),
		strconv.FormatInt(s.TurnCount, 10), strconv.FormatInt(s.ToolCallCount, 10), strconv.FormatInt(s.InputTokens, 10),
		strconv.FormatInt(s.OutputTokens, 10), s.EstimatedCostUSD.String(), s.StorageDriver, s.SourcePath,
		s.LastActivityAt.UTC().Format(time.RFC3339),
	})
}

// CSV quoting alone does not stop spreadsheet readers interpreting a prompt as a formula.
func writeCSV(w *csv.Writer, fields []string) error {
	for i, v := range fields {
		trimmed := strings.TrimSpace(v)
		if trimmed != "" && strings.IndexByte("=+-@", trimmed[0]) >= 0 {
			fields[i] = "'" + v
		}
	}
	return w.Write(fields)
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

	id, err := r.PathInt("session")
	if err != nil {
		return web.Fail(err)
	}

	session, err := model.Query[models.TraceSession]().
		WhereEq("id", id).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	if err := model.Delete(r, &session); err != nil {
		return web.Fail(err)
	}

	spanley.RecordAudit(r, org.ID, &user.ID, nil, "session.deleted", "trace_session", strconv.FormatInt(id, 10), map[string]any{
		"agent_type": session.AgentType,
	}, r.IP())

	// A failed immediate attempt stays in the durable cleanup queue.
	if err := services.From(r).TraceStore.CleanObjects(r, 16); err != nil {
		inertia.Flash(r, "status", "Session deleted. Object cleanup will retry.")
	} else {
		inertia.Flash(r, "status", "Session deleted. Remaining objects are queued for cleanup.")
	}
	return web.Redirect("/sessions")
}

func buildFilteredSessionQuery(orgID int64, filters FilterQuery) *model.Builder[models.TraceSession] {
	q := model.Query[models.TraceSession]().WhereEq("organization_id", orgID)
	if v := splitList(filters.Agent); len(v) > 0 {
		q = q.WhereIn("agent_type", v)
	}
	if v := splitIDs(filters.DeviceID); len(v) > 0 {
		q = q.WhereIn("device_id", v)
	}
	if v := splitIDs(filters.UserID); len(v) > 0 {
		q = q.WhereIn("user_id", v)
	}
	if v := splitList(filters.Project); len(v) > 0 {
		q = q.WhereIn("project_name", v)
	}
	if v := splitList(filters.Model); len(v) > 0 {
		q = q.WhereIn("model_name", v)
	}
	if v := splitList(filters.Storage); len(v) > 0 {
		q = q.WhereIn("storage_driver", v)
	}
	if from, err := time.Parse(time.DateOnly, strings.TrimSpace(filters.From)); err == nil {
		q = q.WhereRaw("last_activity_at >= ?", from)
	}
	if to, err := time.Parse(time.DateOnly, strings.TrimSpace(filters.To)); err == nil {
		q = q.WhereRaw("last_activity_at < ?", to.AddDate(0, 0, 1))
	}
	if s := strings.TrimSpace(filters.Search); s != "" {
		like := "%" + s + "%"
		// The builder's Where only knows portable operators, so case-insensitive matching uses raw ILIKE.
		q = q.WhereGroup(func(g *model.Builder[models.TraceSession]) *model.Builder[models.TraceSession] {
			g = g.WhereRaw("title ilike ?", like)
			for _, col := range []string{"project_name", "git_branch", "git_repo", "model_name", "source_path", "external_session_id"} {
				g = g.OrWhereRaw(col+" ilike ?", like)
			}
			return g
		})
	}
	return q
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
