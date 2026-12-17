// Package sessionevents streams a session's full event log to the session page in keyset-paginated chunks,
// so sessions of any size load without an upper bound on the number of events.
package sessionevents

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/spanley"
)

const chunkSize = 1000

// S3-backed payloads are fetched one object per event, so a chunk resolves them concurrently.
const payloadConcurrency = 16

type IndexQuery struct {
	After int64 `json:"after"`
	// Until bounds a page by the next page's start (inclusive), for pages the client loads side by side.
	Until int64 `json:"until"`
}

type Event struct {
	ID               int64           `json:"id"`
	Sequence         int64           `json:"sequence"`
	EventKey         string          `json:"event_key"`
	EventType        string          `json:"event_type"`
	Role             *string         `json:"role"`
	Model            *string         `json:"model"`
	ToolName         *string         `json:"tool_name"`
	ContentPreview   *string         `json:"content_preview"`
	InputTokens      int64           `json:"input_tokens"`
	OutputTokens     int64           `json:"output_tokens"`
	CacheReadTokens  int64           `json:"cache_read_tokens"`
	CacheWriteTokens int64           `json:"cache_write_tokens"`
	RawBytes         int64           `json:"raw_bytes"`
	StorageDriver    string          `json:"storage_driver"`
	StorageKey       *string         `json:"storage_key"`
	SourceOffset     int64           `json:"source_offset"`
	OccurredAt       time.Time       `json:"occurred_at"`
	ResolvedPayload  json.RawMessage `json:"resolved_payload"`
	// PayloadOmitted marks bookkeeping events sent without a payload; PayloadClipped marks payloads whose long
	// strings were shortened. Either way the full payload is one request away (Show).
	PayloadOmitted bool `json:"payload_omitted"`
	PayloadClipped bool `json:"payload_clipped"`
}

func Index(r *web.Request) *web.Response {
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
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}

	if query.After < 0 || query.Until < 0 || query.Until > 0 && query.Until <= query.After {
		return web.Abort(http.StatusBadRequest)
	}
	// Only the first request plans the parallel ranges. Apply both budgets
	// even to explicit ranges, since a payload can grow between requests.
	plan := query.After == 0 && query.Until == 0
	refs := db.Table("trace_events").Select("id", "raw_bytes").
		WhereEq("trace_session_id", session.ID).WhereEq("organization_id", org.ID).
		WhereGt("id", query.After).OrderBy("id")
	if query.Until > 0 {
		refs = refs.WhereRaw("id <= ?", query.Until)
	}
	if !plan {
		refs = refs.Limit(chunkSize + 1)
	}
	var pageStarts []int64
	if plan {
		pageStarts = []int64{0}
	}
	var next *int64
	var count int
	var size, last int64
	var ids []int64
	for ref, err := range refs.Cursor[spanley.EventRef](r) {
		if err != nil {
			return web.Fail(err)
		}
		if count >= chunkSize || count > 0 && size+ref.RawBytes > spanley.EventPageBytes {
			if !plan {
				next = &last
				break
			}
			pageStarts = append(pageStarts, last)
			count, size = 0, 0
		}
		if len(pageStarts) <= 1 {
			ids = append(ids, ref.ID)
		}
		count++
		size += ref.RawBytes
		last = ref.ID
	}
	rows, err := model.Query[models.TraceEvent]().WhereEq("trace_session_id", session.ID).WhereEq("organization_id", org.ID).WhereIn("id", ids).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) != len(ids) {
		return web.Abort(http.StatusServiceUnavailable)
	}

	store := services.From(r).TraceStore
	events := make([]Event, len(rows))
	failed := make([]bool, len(rows))
	var wg sync.WaitGroup
	sem := make(chan struct{}, payloadConcurrency)
	for i := range rows {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer func() { <-sem; wg.Done() }()
			payload, err := store.LoadPayload(r, &rows[i])
			if err != nil || len(payload) == 0 {
				failed[i] = true
				return
			}
			display, omitted, clipped := spanley.DisplayPayload(session.AgentType, payload)
			if omitted {
				display = json.RawMessage(`null`)
			}
			events[i] = toEvent(&rows[i], display)
			events[i].PayloadOmitted = omitted
			events[i].PayloadClipped = clipped
		}(i)
	}
	wg.Wait()

	for _, missing := range failed {
		if missing {
			return web.JSON(map[string]string{"error": "Trace payload temporarily unavailable"}).WithStatus(http.StatusServiceUnavailable)
		}
	}
	body := map[string]any{
		"events":     events,
		"next_after": next,
		"total":      session.EventCount,
	}
	if pageStarts != nil {
		body["page_starts"] = pageStarts
	}
	return compressedJSON(r, body)
}

// compressedJSON gzips a JSON response for clients that accept it. Pages of trace events run to megabytes of
// JSON that compresses about five to one.
func compressedJSON(r *web.Request, value any) *web.Response {
	if !acceptsGzip(r.Header.Get("Accept-Encoding")) {
		return web.JSON(value)
	}
	return web.Stream(func(w io.Writer) error {
		buf := bufio.NewWriterSize(w, 64<<10)
		gz, err := gzip.NewWriterLevel(buf, gzip.DefaultCompression)
		if err != nil {
			return err
		}
		if err := json.NewEncoder(gz).Encode(value); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
		return buf.Flush()
	}).
		WithHeader("Content-Type", "application/json").
		WithHeader("Content-Encoding", "gzip").
		WithHeader("Vary", "Accept-Encoding")
}

func acceptsGzip(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") {
			return strings.ReplaceAll(strings.TrimSpace(params), " ", "") != "q=0"
		}
	}
	return false
}

// Show returns one event with its complete, unclipped payload.
func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	org, _, err := spanley.ActiveOrganization(r, user)
	if err != nil {
		return web.Fail(err)
	}
	sessionID, err := r.PathInt("session")
	if err != nil {
		return web.Fail(err)
	}
	eventID, err := r.PathInt("event")
	if err != nil {
		return web.Fail(err)
	}
	event, err := model.Query[models.TraceEvent]().
		WhereEq("id", eventID).
		WhereEq("trace_session_id", sessionID).
		WhereEq("organization_id", org.ID).
		First(r)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	payload, err := services.From(r).TraceStore.LoadPayload(r, &event)
	if err != nil || len(payload) == 0 {
		return web.Abort(http.StatusServiceUnavailable)
	}
	return compressedJSON(r, toEvent(&event, payload))
}

func toEvent(e *models.TraceEvent, payload json.RawMessage) Event {
	return Event{
		ID:               e.ID,
		Sequence:         e.Sequence,
		EventKey:         e.EventKey,
		EventType:        e.EventType,
		Role:             e.Role,
		Model:            e.Model,
		ToolName:         e.ToolName,
		ContentPreview:   e.ContentPreview,
		InputTokens:      e.InputTokens,
		OutputTokens:     e.OutputTokens,
		CacheReadTokens:  e.CacheReadTokens,
		CacheWriteTokens: e.CacheWriteTokens,
		RawBytes:         e.RawBytes,
		StorageDriver:    e.StorageDriver,
		StorageKey:       e.StorageKey,
		SourceOffset:     e.SourceOffset,
		OccurredAt:       e.OccurredAt,
		ResolvedPayload:  payload,
	}
}
