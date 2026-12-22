package spanley

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"app/models"
)

type IngestEventInput struct {
	EventKey         string          `json:"event_key"`
	Sequence         int64           `json:"sequence"`
	EventType        string          `json:"event_type"`
	Role             string          `json:"role"`
	Model            string          `json:"model"`
	ToolName         string          `json:"tool_name"`
	ToolCalls        int             `json:"tool_calls"`
	ContentPreview   string          `json:"content_preview"`
	InputTokens      int64           `json:"input_tokens"`
	OutputTokens     int64           `json:"output_tokens"`
	CacheReadTokens  int64           `json:"cache_read_tokens"`
	CacheWriteTokens int64           `json:"cache_write_tokens"`
	SourceOffset     int64           `json:"source_offset"`
	OccurredAt       *time.Time      `json:"occurred_at"`
	RawPayload       json.RawMessage `json:"raw_payload"`
}

type IngestSessionInput struct {
	AgentType         string             `json:"agent_type"`
	ExternalSessionID string             `json:"external_session_id"`
	Title             string             `json:"title"`
	SourcePath        string             `json:"source_path"`
	WorkingDirectory  string             `json:"working_directory"`
	ProjectName       string             `json:"project_name"`
	GitRepo           string             `json:"git_repo"`
	GitBranch         string             `json:"git_branch"`
	ModelName         string             `json:"model_name"`
	AgentVersion      string             `json:"agent_version"`
	Status            string             `json:"status"`
	StartedAt         *time.Time         `json:"started_at"`
	LastActivityAt    *time.Time         `json:"last_activity_at"`
	Metadata          map[string]any     `json:"metadata"`
	Events            []IngestEventInput `json:"events"`
}

type IngestBatchRequest struct {
	Sessions []IngestSessionInput `json:"sessions"`
}

type IngestBatchResult struct {
	SessionsUpserted int   `json:"sessions_upserted"`
	EventsInserted   int   `json:"events_inserted"`
	EventsUpdated    int   `json:"events_updated"`
	EventsSkipped    int   `json:"events_skipped"`
	BytesStored      int64 `json:"bytes_stored"`
}

// Limits apply independently to wire bytes and decompressed JSON.
const MaxIngestBodyBytes = 8 << 20
const MaxLargeBodyBytes = 64 << 20

// varcharMax is the width of the schema builder's String columns; longer values are cut rather than failing
// the whole batch.
const varcharMax = 255

// lastSeenEvery is how stale devices.last_seen_at may get before a request refreshes it. The column is
// indexed, so writing it on every request would make each update a non-HOT one.
const lastSeenEvery = time.Minute

// IngestBatch stores a client's batch. Each session commits on its own, under a lock on its row, so a retried
// or concurrent batch can neither double count nor lose a rollup update; events already stored are skipped, or
// updated in place when the client re-sends them changed (OpenCode rewrites a message as it streams).
func IngestBatch(
	ctx context.Context,
	_ *TraceStore,
	pricing *Pricing,
	org *models.Organization,
	device *models.Device,
	req IngestBatchRequest,
) (IngestBatchResult, error) {
	var result IngestBatchResult
	if device.OrganizationID != org.ID {
		return result, fmt.Errorf("device belongs to a different organization")
	}
	prices := pricing.Current(ctx)

	in := sessionIngest{prices: prices, org: org, device: device}
	for _, sIn := range req.Sessions {
		if !models.IsValidAgentType(sIn.AgentType) || sessionKey(sIn.ExternalSessionID) == "" {
			return result, fmt.Errorf("invalid agent type or session identifier")
		}
		var got sessionResult
		err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
			var err error
			got, err = in.ingest(ctx, sIn)
			return err
		})
		if err != nil {
			return result, err
		}
		result.SessionsUpserted++
		result.EventsInserted += got.inserted
		result.EventsUpdated += got.updated
		result.EventsSkipped += got.skipped
		result.BytesStored += got.bytes
	}

	return result, touchDevice(ctx, device, 0, 0, 0)
}

type sessionIngest struct {
	prices *Catalogue
	org    *models.Organization
	device *models.Device
}

// DeviceOwner is the member a device's sessions are credited to, and that member's first team.
type DeviceOwner struct {
	UserID *int64
	TeamID *int64
}

// LockDeviceOwner reads the current owner and holds the device row for the rest of the transaction,
// so a session created while an admin assigns the device is not left with the previous owner.
func LockDeviceOwner(ctx context.Context, deviceID int64) (DeviceOwner, error) {
	rows, err := db.Select[DeviceOwner](ctx, `
		select d.user_id, (
			select tm.team_id from team_members tm
			where tm.organization_id = d.organization_id and tm.user_id = d.user_id
			order by tm.id limit 1
		) as team_id
		from devices d where d.id = ? for no key update of d
	`, deviceID)
	if err != nil {
		return DeviceOwner{}, fmt.Errorf("find device owner: %w", err)
	}
	if len(rows) == 0 {
		return DeviceOwner{}, errors.New("device no longer exists")
	}
	return rows[0], nil
}

type sessionResult struct {
	inserted, updated, skipped int
	bytes                      int64
}

// rollup is what a batch adds to a session's totals.
type rollup struct {
	events, turns, tools, in, out, cacheRead, cacheWrite, bytes int64
	cost                                                        float64
}

func (r *rollup) add(ev *models.TraceEvent, sign int64) {
	r.events += sign
	if isTurn(ev.EventType) {
		r.turns += sign
	}
	r.tools += sign * ev.ToolCalls
	r.in += sign * ev.InputTokens
	r.out += sign * ev.OutputTokens
	r.cacheRead += sign * ev.CacheReadTokens
	r.cacheWrite += sign * ev.CacheWriteTokens
	r.bytes += sign * ev.RawBytes
	r.cost += float64(sign) * ev.CostUSD.Float64()
}

func isTurn(eventType string) bool {
	return eventType == "user_message" || eventType == "assistant_message"
}

// storedEvent is the part of a stored event that decides whether a re-sent copy changed it.
type storedEvent struct {
	PayloadDigest    string
	Role             *string
	ID               int64
	EventKey         string
	EventType        string
	Model            *string
	ToolName         *string
	ToolCalls        int64
	ContentPreview   *string
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	RawBytes         int64
	CostUSD          numeric.Decimal
	OccurredAt       time.Time
	StorageKey       *string
	Sequence         int64
}

func (s storedEvent) asEvent() models.TraceEvent {
	return models.TraceEvent{
		EventType:        s.EventType,
		ToolCalls:        s.ToolCalls,
		InputTokens:      s.InputTokens,
		OutputTokens:     s.OutputTokens,
		CacheReadTokens:  s.CacheReadTokens,
		CacheWriteTokens: s.CacheWriteTokens,
		RawBytes:         s.RawBytes,
		CostUSD:          s.CostUSD,
	}
}

func (s storedEvent) sameAs(ev *models.TraceEvent, hasTime bool) bool {
	return s.PayloadDigest == ev.PayloadDigest && deref(s.Role) == deref(ev.Role) && s.EventType == ev.EventType &&
		deref(s.Model) == deref(ev.Model) &&
		deref(s.ToolName) == deref(ev.ToolName) &&
		s.ToolCalls == ev.ToolCalls &&
		deref(s.ContentPreview) == deref(ev.ContentPreview) &&
		s.InputTokens == ev.InputTokens &&
		s.OutputTokens == ev.OutputTokens &&
		s.CacheReadTokens == ev.CacheReadTokens &&
		s.CacheWriteTokens == ev.CacheWriteTokens &&
		(!hasTime || s.OccurredAt.Equal(ev.OccurredAt.Truncate(time.Microsecond)))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (in *sessionIngest) ingest(ctx context.Context, sIn IngestSessionInput) (sessionResult, error) {
	var res sessionResult
	now := time.Now().UTC()

	projectName := strings.TrimSpace(sIn.ProjectName)
	if projectName == "" && sIn.WorkingDirectory != "" {
		projectName = filepath.Base(strings.TrimRight(sIn.WorkingDirectory, "/\\"))
	}

	// True thread timestamps come from session metadata and event timestamps, never the time of ingestion
	// unless the batch has none at all.
	var earliest, latest *time.Time
	widen := func(t *time.Time) {
		if t == nil || t.IsZero() {
			return
		}
		u := t.UTC()
		if earliest == nil || u.Before(*earliest) {
			earliest = &u
		}
		if latest == nil || u.After(*latest) {
			cp := u
			latest = &cp
		}
	}
	widen(sIn.StartedAt)
	widen(sIn.LastActivityAt)
	for _, eIn := range sIn.Events {
		widen(eIn.OccurredAt)
	}

	session, created, err := in.lockSession(ctx, sIn, projectName, earliest, latest, now)
	if err != nil {
		return res, err
	}

	keys := make([]string, len(sIn.Events))
	for i, eIn := range sIn.Events {
		keys[i] = eventKeyOf(eIn, i)
	}
	existing := map[string]storedEvent{}
	if !created && len(keys) > 0 {
		rows, err := db.Table("trace_events").
			Select("id", "event_key", "payload_digest", "role", "event_type", "model", "tool_name", "tool_calls", "content_preview",
				"input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "raw_bytes",
				"cost_usd", "occurred_at", "storage_key", "sequence").
			WhereEq("trace_session_id", session.ID).
			WhereIn("event_key", keys).
			Get[storedEvent](ctx)
		if err != nil {
			return res, fmt.Errorf("find stored events: %w", err)
		}
		for _, row := range rows {
			existing[row.EventKey] = row
		}
	}

	var (
		delta          rollup
		fresh          []models.TraceEvent
		latestModel    string
		latestTitle    string
		startedAt      = session.StartedAt
		lastActivityAt = session.LastActivityAt
		lastKnown      = session.LastActivityAt
		seen           = map[string]bool{}
	)
	if earliest != nil && earliest.Before(startedAt) {
		startedAt = *earliest
	}
	if latest != nil && latest.After(lastActivityAt) {
		lastActivityAt = *latest
		lastKnown = *latest
	}

	for idx, eIn := range sIn.Events {
		key := keys[idx]
		if seen[key] {
			res.skipped++
			continue
		}
		seen[key] = true

		ev, raw := in.event(session, sIn, eIn, key)
		hasTime := eIn.OccurredAt != nil && !eIn.OccurredAt.IsZero()
		if hasTime {
			ev.OccurredAt = eIn.OccurredAt.UTC()
			lastKnown = ev.OccurredAt
		} else {
			ev.OccurredAt = lastKnown
		}

		if old, ok := existing[key]; ok {
			if old.sameAs(&ev, hasTime) {
				res.skipped++
				continue
			}
			if !hasTime {
				ev.OccurredAt = old.OccurredAt
			}
			if err := in.update(ctx, old, &ev, raw); err != nil {
				return res, err
			}
			before := old.asEvent()
			delta.add(&before, -1)
			delta.add(&ev, 1)
			res.updated++
		} else {
			if ev.Sequence == 0 {
				ev.Sequence = session.EventCount + delta.events + 1
			}
			in.stage(&ev, raw)
			fresh = append(fresh, ev)
			delta.add(&ev, 1)
			res.inserted++
			res.bytes += ev.RawBytes
		}

		if m := ev.Model; m != nil {
			latestModel = *m
		} else if sIn.ModelName != "" {
			latestModel = sIn.ModelName
		}
		if ev.EventType == "user_message" && ev.ContentPreview != nil && latestTitle == "" && deref(session.Title) == "" {
			latestTitle = truncateString(*ev.ContentPreview, 110)
		}
	}

	if err := model.InsertMany(ctx, fresh); err != nil {
		return res, fmt.Errorf("store trace events: %w", err)
	}
	if res.updated > 0 {
		// An update can move an event to another day, model or tool, so recount the session.
		if err := RebuildRollups(ctx, []int64{session.ID}); err != nil {
			return res, err
		}
	} else if err := addToRollups(ctx, fresh); err != nil {
		return res, err
	}

	set := db.Values{
		"started_at":       startedAt,
		"last_activity_at": lastActivityAt,
		"storage_driver":   in.org.TraceStorageDriver,
	}
	if sIn.Title != "" {
		set["title"] = truncateString(sanitizeUTF8(sIn.Title), 200)
	} else if latestTitle != "" {
		set["title"] = latestTitle
	}
	for col, v := range map[string]string{
		"working_directory": sIn.WorkingDirectory,
		"project_name":      projectName,
		"git_repo":          sIn.GitRepo,
		"git_branch":        sIn.GitBranch,
		"agent_version":     sIn.AgentVersion,
		"model_name":        firstNonEmpty(latestModel, sIn.ModelName),
	} {
		if v != "" {
			if col == "working_directory" {
				set[col] = sanitizeUTF8(v)
			} else {
				set[col] = column(v)
			}
		}
	}
	if !created && delta == (rollup{}) && res.inserted == 0 && !sessionChanges(session, set) {
		return res, nil
	}

	assign := make([]string, 0, len(set)+9)
	args := make([]any, 0, len(set)+10)
	for col, v := range set {
		assign = append(assign, col+" = ?")
		args = append(args, v)
	}
	assign = append(assign,
		"event_count = event_count + ?", "turn_count = turn_count + ?", "tool_call_count = tool_call_count + ?",
		"input_tokens = input_tokens + ?", "output_tokens = output_tokens + ?",
		"cache_read_tokens = cache_read_tokens + ?", "cache_write_tokens = cache_write_tokens + ?",
		"raw_bytes = raw_bytes + ?", "estimated_cost_usd = estimated_cost_usd + ?::numeric", "updated_at = ?")
	args = append(args, delta.events, delta.turns, delta.tools, delta.in, delta.out, delta.cacheRead,
		delta.cacheWrite, delta.bytes, usd(delta.cost).String(), now, session.ID)
	if _, err := db.Exec(ctx, "update trace_sessions set "+strings.Join(assign, ", ")+" where id = ?", args...); err != nil {
		return res, fmt.Errorf("update session rollup: %w", err)
	}

	var newSessions int64
	if created {
		newSessions = 1
	}
	if err := touchDevice(ctx, in.device, newSessions, int64(res.inserted), delta.bytes); err != nil {
		return res, err
	}
	return res, nil
}

// sessionChanges reports whether writing set would change the stored session.
func sessionChanges(s models.TraceSession, set db.Values) bool {
	current := map[string]any{
		"started_at":        s.StartedAt,
		"last_activity_at":  s.LastActivityAt,
		"storage_driver":    s.StorageDriver,
		"title":             deref(s.Title),
		"working_directory": deref(s.WorkingDirectory),
		"project_name":      deref(s.ProjectName),
		"git_repo":          deref(s.GitRepo),
		"git_branch":        deref(s.GitBranch),
		"agent_version":     deref(s.AgentVersion),
		"model_name":        deref(s.ModelName),
	}
	for col, v := range set {
		switch v := v.(type) {
		case time.Time:
			if !v.Truncate(time.Microsecond).Equal(current[col].(time.Time)) {
				return true
			}
		default:
			if v != current[col] {
				return true
			}
		}
	}
	return false
}

// lockSession finds the session and locks its row for the rest of the transaction, creating it first when
// it is new. Two batches that race to create it both end up holding the one row.
func (in *sessionIngest) lockSession(
	ctx context.Context,
	sIn IngestSessionInput,
	projectName string,
	earliest, latest *time.Time,
	now time.Time,
) (models.TraceSession, bool, error) {
	find := func() (models.TraceSession, error) {
		return model.Query[models.TraceSession]().
			WhereEq("organization_id", in.org.ID).
			WhereEq("device_id", in.device.ID).
			WhereEq("agent_type", sIn.AgentType).
			WhereEq("external_session_id", sessionKey(sIn.ExternalSessionID)).
			LockForUpdate().
			First(ctx)
	}
	session, err := find()
	if err == nil {
		return session, false, nil
	}
	if !db.IsNotFound(err) {
		return session, false, fmt.Errorf("find trace session: %w", err)
	}

	owner, err := LockDeviceOwner(ctx, in.device.ID)
	if err != nil {
		return session, false, err
	}
	startedAt := now
	if earliest != nil {
		startedAt = *earliest
	}
	lastAct := startedAt
	if latest != nil {
		lastAct = *latest
	}
	status := strings.TrimSpace(sIn.Status)
	if status == "" {
		status = "active"
	}
	meta := sIn.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	session = models.TraceSession{
		OrganizationID:    in.org.ID,
		DeviceID:          &in.device.ID,
		UserID:            owner.UserID,
		TeamID:            owner.TeamID,
		AgentType:         sIn.AgentType,
		ExternalSessionID: sessionKey(sIn.ExternalSessionID),
		Title:             columnPtr(truncateString(sIn.Title, 200)),
		SourcePath:        sanitizeUTF8(sIn.SourcePath),
		WorkingDirectory:  strPtrOrNil(sIn.WorkingDirectory),
		ProjectName:       columnPtr(projectName),
		GitRepo:           columnPtr(sIn.GitRepo),
		GitBranch:         columnPtr(sIn.GitBranch),
		ModelName:         columnPtr(sIn.ModelName),
		AgentVersion:      columnPtr(sIn.AgentVersion),
		Status:            column(status),
		StorageDriver:     in.org.TraceStorageDriver,
		Metadata:          db.NewJSON(meta),
		StartedAt:         startedAt,
		LastActivityAt:    lastAct,
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		return model.Create(ctx, &session)
	})
	if db.IsUniqueViolation(err) {
		session, err = find()
		return session, false, err
	}
	if err != nil {
		return session, false, fmt.Errorf("create trace session: %w", err)
	}
	return session, true, nil
}

// event builds the row for an incoming event, priced with the catalogue in use.
func (in *sessionIngest) event(session models.TraceSession, sIn IngestSessionInput, eIn IngestEventInput, key string) (models.TraceEvent, json.RawMessage) {
	evType := column(eIn.EventType)
	if evType == "" {
		evType = "raw"
	}
	toolCalls := int64(eIn.ToolCalls)
	if toolCalls <= 0 && (evType == "tool_use" || strings.TrimSpace(eIn.ToolName) != "") {
		toolCalls = 1
	}
	modelForCost := firstNonEmpty(eIn.Model, sIn.ModelName, deref(session.ModelName))
	cost := in.prices.Cost(modelForCost, eIn.InputTokens, eIn.OutputTokens, eIn.CacheReadTokens, eIn.CacheWriteTokens)
	raw := sanitizeJSONForPostgres(eIn.RawPayload)
	// Hash a stable object order without rounding large integer identifiers.
	canonical := jsontext.Value(raw).Clone()
	if err := canonical.Format(jsontext.ReorderRawObjects(true)); err != nil {
		canonical = jsontext.Value(raw)
	}
	digest := sha256.Sum256(canonical)

	return models.TraceEvent{
		OrganizationID:   in.org.ID,
		TraceSessionID:   session.ID,
		Sequence:         eIn.Sequence,
		EventKey:         key,
		PayloadDigest:    hex.EncodeToString(digest[:]),
		EventType:        evType,
		Role:             columnPtr(eIn.Role),
		Model:            columnPtr(eIn.Model),
		ToolName:         columnPtr(eIn.ToolName),
		ToolCalls:        toolCalls,
		ContentPreview:   strPtrOrNil(truncateString(strings.TrimSpace(sanitizeUTF8(eIn.ContentPreview)), 1200)),
		InputTokens:      eIn.InputTokens,
		OutputTokens:     eIn.OutputTokens,
		CacheReadTokens:  eIn.CacheReadTokens,
		CacheWriteTokens: eIn.CacheWriteTokens,
		CostUSD:          usd(cost),
		RawBytes:         int64(len(raw)),
		SourceOffset:     eIn.SourceOffset,
	}, raw
}

// PostgreSQL durably stages S3 uploads in the same commit as the cursor
// acknowledgement. A worker swaps the inline copy for its immutable object.
func (in *sessionIngest) stage(ev *models.TraceEvent, raw json.RawMessage) {
	inline := db.NewJSON(raw)
	ev.RawPayload = &inline
	ev.StorageDriver = models.StorageDriverDatabase
	ev.OffloadPending = in.org.TraceStorageDriver == models.StorageDriverS3
}

// update rewrites a stored event with the newer copy the client sent.
func (in *sessionIngest) update(ctx context.Context, old storedEvent, ev *models.TraceEvent, raw json.RawMessage) error {
	in.stage(ev, raw)
	_, err := db.Table("trace_events").WhereEq("id", old.ID).Update(ctx, db.Values{
		"event_type":         ev.EventType,
		"payload_digest":     ev.PayloadDigest,
		"offload_pending":    ev.OffloadPending,
		"role":               ev.Role,
		"model":              ev.Model,
		"tool_name":          ev.ToolName,
		"tool_calls":         ev.ToolCalls,
		"content_preview":    ev.ContentPreview,
		"input_tokens":       ev.InputTokens,
		"output_tokens":      ev.OutputTokens,
		"cache_read_tokens":  ev.CacheReadTokens,
		"cache_write_tokens": ev.CacheWriteTokens,
		"cost_usd":           ev.CostUSD,
		"raw_bytes":          ev.RawBytes,
		"storage_driver":     ev.StorageDriver,
		"raw_payload":        ev.RawPayload,
		"storage_key":        ev.StorageKey,
		"source_offset":      ev.SourceOffset,
		"occurred_at":        ev.OccurredAt,
		"updated_at":         time.Now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("update trace event: %w", err)
	}
	return nil
}

// touchDevice adds a batch's new sessions, events and bytes to the device's counters, and refreshes
// last_seen_at when it is stale. It writes nothing when there is nothing to change.
func touchDevice(ctx context.Context, device *models.Device, sessions, events, bytes int64) error {
	now := time.Now().UTC()
	stale := device.LastSeenAt == nil || now.Sub(*device.LastSeenAt) >= lastSeenEvery
	if sessions == 0 && events == 0 && bytes == 0 && !stale {
		return nil
	}
	_, err := db.Exec(ctx, `
		update devices set
			total_sessions = total_sessions + ?,
			total_events = total_events + ?,
			total_bytes = total_bytes + ?,
			last_seen_at = case when last_seen_at is null or last_seen_at < ? then ? else last_seen_at end
		where id = ?
	`, sessions, events, bytes, now.Add(-lastSeenEvery), now, device.ID)
	if err != nil {
		return fmt.Errorf("update device counters: %w", err)
	}
	if stale {
		device.LastSeenAt = &now
	}
	return nil
}

func eventKeyOf(eIn IngestEventInput, idx int) string {
	key := strings.TrimSpace(eIn.EventKey)
	if key == "" {
		key = fmt.Sprintf("seq:%d:%d", eIn.Sequence, idx)
	}
	return sessionKey(key)
}

// sessionKey fits an identifier into a String column without two long ones colliding: an over-long one keeps
// its start and gains a hash of the whole.
func sessionKey(s string) string {
	s = strings.TrimSpace(sanitizeUTF8(s))
	if utf8.RuneCountInString(s) <= varcharMax {
		return s
	}
	sum := sha256.Sum256([]byte(s))
	return string([]rune(s)[:varcharMax-17]) + "#" + hex.EncodeToString(sum[:8])
}

// column fits a value into a String column.
func column(s string) string {
	s = strings.TrimSpace(sanitizeUTF8(s))
	if utf8.RuneCountInString(s) <= varcharMax {
		return s
	}
	return truncateString(s, varcharMax)
}

func columnPtr(s string) *string {
	s = column(s)
	if s == "" {
		return nil
	}
	return &s
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// usd rounds a dollar amount to the precision cost columns keep.
func usd(v float64) numeric.Decimal {
	d, _ := numeric.Parse(fmt.Sprintf("%.10f", v))
	return d
}

func strPtrOrNil(s string) *string {
	s = strings.TrimSpace(sanitizeUTF8(s))
	if s == "" {
		return nil
	}
	return &s
}

func sanitizeUTF8(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.ToValidUTF8(s, "")
}

// sanitizeJSONForPostgres strips NUL bytes and escaped \u0000 sequences that PostgreSQL JSONB rejects (SQLSTATE 22021).
func sanitizeJSONForPostgres(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	cleaned := bytes.ReplaceAll(raw, []byte{0}, nil)
	cleaned = bytes.ReplaceAll(cleaned, []byte(`\u0000`), nil)
	cleaned = bytes.ReplaceAll(cleaned, []byte(`\U0000`), nil)
	cleaned = []byte(strings.ToValidUTF8(string(cleaned), ""))
	if !json.Valid(cleaned) {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(cleaned)
}

func truncateString(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}
