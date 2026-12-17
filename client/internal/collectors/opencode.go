package collectors

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/config"
)

type OpenCodeCollector struct{}

func (OpenCodeCollector) Name() string { return "opencode" }

func openCodeDBPath(opts Options) string {
	return filepath.Join(resolveHome(opts), ".local", "share", "opencode", "opencode.db")
}

func (c OpenCodeCollector) Discover(opts Options) ([]SourceInfo, error) {
	dbPath := openCodeDBPath(opts)
	info, err := os.Stat(dbPath)
	if err != nil || info.Size() == 0 {
		return nil, nil
	}
	return []SourceInfo{
		{
			AgentType: c.Name(),
			Path:      dbPath,
			SizeBytes: info.Size(),
			ModTime:   info.ModTime().UTC().Format("2006-01-02T15:04:05Z"),
		},
	}, nil
}

// openCodePage bounds how many messages are read into one Unit.
const openCodePage = 2000

// Stop before consuming the next row so the same watermark can resume it.
var errPageFull = errors.New("message page reached its byte budget")

func (c OpenCodeCollector) Collect(ctx context.Context, state *config.State, opts Options, emit Emit) error {
	dbPath := openCodeDBPath(opts)
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	// Skip the database entirely while neither it nor its WAL changed since the last complete read.
	statKey := "opencode:files:" + dbPath
	fp := openCodeFingerprint(dbPath)
	if fp != "" && state.Get(statKey).Fingerprint == fp {
		return nil
	}

	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(2000)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)

	// A schema read error must leave the fingerprint untouched for retry.
	tables := map[string]bool{}
	err = queryRows(ctx, sqlDB, "select name from sqlite_master where type='table'", nil, func(rows *sql.Rows) error {
		var table string
		if err := rows.Scan(&table); err != nil {
			return err
		}
		tables[table] = true
		return nil
	})
	if err != nil {
		return fmt.Errorf("read schema: %w", err)
	}
	v1 := tables["session"] && tables["message"]
	v2 := tables["session_v2"] && tables["session_message"]
	if !v1 && !v2 {
		return errors.New("no supported OpenCode message tables")
	}
	budget := &messageBudget{remaining: opts.MaxEventsFile, limited: opts.MaxEventsFile > 0}
	if v1 {
		if err := c.collectV1(ctx, sqlDB, dbPath, state, budget, v2, emit); err != nil {
			return fmt.Errorf("opencode v1: %w", err)
		}
	}
	if v2 && budget.pageSize() > 0 {
		if err := c.collectV2(ctx, sqlDB, dbPath, state, budget, emit); err != nil {
			return fmt.Errorf("opencode v2: %w", err)
		}
	}
	// Revisit the DB even if it hasn't changed when we stopped at the limit.
	if budget.pageSize() == 0 {
		return nil
	}
	if fp != "" {
		return emit(Unit{CursorKey: statKey, Cursor: config.FileCursor{Fingerprint: fp}})
	}
	return nil
}

// openCodeFingerprint summarises the database and its WAL by size and mtime.
func openCodeFingerprint(dbPath string) string {
	var parts []string
	for _, p := range []string{dbPath, dbPath + "-wal"} {
		info, err := os.Stat(p)
		if err != nil {
			parts = append(parts, "-")
			continue
		}
		parts = append(parts, fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano()))
	}
	return strings.Join(parts, "|")
}

type messageBudget struct {
	remaining int
	limited   bool
}

func (b *messageBudget) pageSize() int {
	if b.limited {
		return min(b.remaining, openCodePage)
	}
	return openCodePage
}

// openCodeBatch groups one page of messages by session, in first-seen order.
type openCodeBatch struct {
	bySession map[string]*api.IngestSession
	order     []string
}

func (b *openCodeBatch) session(id string, mk func() api.IngestSession) *api.IngestSession {
	if b.bySession == nil {
		b.bySession = map[string]*api.IngestSession{}
	}
	sess, ok := b.bySession[id]
	if !ok {
		s := mk()
		sess = &s
		b.bySession[id] = sess
		b.order = append(b.order, id)
	}
	return sess
}

// emit sends the page's sessions; the page's cursor rides on the last one, so it is committed only after
// every message of the page was acknowledged.
func (b *openCodeBatch) emit(emit Emit, key string, cur config.FileCursor) error {
	for i, sid := range b.order {
		u := Unit{Session: b.bySession[sid]}
		if i == len(b.order)-1 {
			u.CursorKey, u.Cursor = key, cur
		}
		if err := emit(u); err != nil {
			return err
		}
	}
	return nil
}

// Messages are read by time_updated, so one that OpenCode rewrites after a sync (a streaming reply getting
// its final text and tokens) is sent again under the same event key, and the server updates it.
func (c OpenCodeCollector) collectV1(ctx context.Context, sqlDB *sql.DB, dbPath string, state *config.State, budget *messageBudget, v2 bool, emit Emit) error {
	cursorKey := "opencode:v1:" + dbPath
	cur := state.Get(cursorKey)

	// Newer OpenCode copies every v1 message into session_message, with its content inline; that copy wins.
	migrated := ""
	if v2 {
		migrated = "\n\t\t  AND NOT EXISTS (SELECT 1 FROM session_message v2 WHERE v2.id = m.id)"
	}
	query := fmt.Sprintf(`
		SELECT m.id, m.session_id, m.time_created, m.time_updated, m.data,
		       COALESCE(s.title, ''), COALESCE(s.directory, ''), COALESCE(s.version, '')
		FROM message m
		LEFT JOIN session s ON s.id = m.session_id
		WHERE (m.time_updated > ? OR (m.time_updated = ? AND m.id > ?))%s
		ORDER BY m.time_updated ASC, m.id ASC
		LIMIT ?
	`, migrated)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		limit := budget.pageSize()
		if limit == 0 {
			return nil
		}
		var batch openCodeBatch
		next := cur
		n, rawBytes := 0, 0
		err := queryRows(ctx, sqlDB, query, []any{cur.WatermarkTime, cur.WatermarkTime, cur.LastID, limit}, func(rows *sql.Rows) error {
			var (
				id, sessID, rawData, title, dir, version string
				timeCreated, timeUpdated                 int64
			)
			if err := rows.Scan(&id, &sessID, &timeCreated, &timeUpdated, &rawData, &title, &dir, &version); err != nil {
				return err // stop here: skipping the row would move the watermark past it for good
			}
			if n > 0 && rawBytes+len(rawData) > ChunkBytes {
				return errPageFull
			}
			rawBytes += len(rawData)
			n++
			next.LineNumber++
			next.WatermarkTime, next.LastID = timeUpdated, id
			sess := batch.session(sessID, func() api.IngestSession {
				return api.IngestSession{
					AgentType:         c.Name(),
					ExternalSessionID: sessID,
					Title:             title,
					SourcePath:        fmt.Sprintf("%s#session:%s", dbPath, sessID),
					WorkingDirectory:  dir,
					ProjectName:       deriveProjectName(dir, "opencode"),
					AgentVersion:      version,
					Status:            "active",
				}
			})
			sess.Events = append(sess.Events, parseOpenCodeEvent(id, next.LineNumber, timeCreated, rawData, sess))
			return nil
		})
		if err != nil && !errors.Is(err, errPageFull) {
			return err
		}
		if n == 0 {
			return nil
		}
		if err := batch.emit(emit, cursorKey, next); err != nil {
			return err
		}
		if budget.limited {
			budget.remaining -= n
		}
		cur = next
		if n < limit && err == nil {
			return nil
		}
	}
}

func (c OpenCodeCollector) collectV2(ctx context.Context, sqlDB *sql.DB, dbPath string, state *config.State, budget *messageBudget, emit Emit) error {
	cursorKey := "opencode:v2:" + dbPath
	cur := state.Get(cursorKey)

	const query = `
		SELECT m.id, m.session_id, m.type, m.seq, m.time_created, m.time_updated, m.data,
		       COALESCE(s.title, ''), COALESCE(s.directory, ''), COALESCE(s.version, ''), COALESCE(s.model, '')
		FROM session_message m
		LEFT JOIN session_v2 s ON s.id = m.session_id
		WHERE (m.time_updated > ? OR (m.time_updated = ? AND m.id > ?))
		  AND m.type <> 'model-switched'
		  AND EXISTS (
		      SELECT 1 FROM session_message conv
		      WHERE conv.session_id = m.session_id
		        AND conv.type IN ('user', 'assistant')
		  )
		ORDER BY m.time_updated ASC, m.id ASC
		LIMIT ?
	`

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		limit := budget.pageSize()
		if limit == 0 {
			return nil
		}
		var batch openCodeBatch
		next := cur
		n, rawBytes := 0, 0
		err := queryRows(ctx, sqlDB, query, []any{cur.WatermarkTime, cur.WatermarkTime, cur.LastID, limit}, func(rows *sql.Rows) error {
			var (
				id, sessID, msgType, rawData, title, dir, version, modelName string
				msgSeq, timeCreated, timeUpdated                             int64
			)
			if err := rows.Scan(&id, &sessID, &msgType, &msgSeq, &timeCreated, &timeUpdated, &rawData, &title, &dir, &version, &modelName); err != nil {
				return err
			}
			if n > 0 && rawBytes+len(rawData) > ChunkBytes {
				return errPageFull
			}
			rawBytes += len(rawData)
			n++
			next.WatermarkTime, next.LastID = timeUpdated, id
			sess := batch.session(sessID, func() api.IngestSession {
				return api.IngestSession{
					AgentType:         c.Name(),
					ExternalSessionID: sessID,
					Title:             title,
					SourcePath:        fmt.Sprintf("%s#session_v2:%s", dbPath, sessID),
					WorkingDirectory:  dir,
					ProjectName:       deriveProjectName(dir, "opencode"),
					ModelName:         extractOpenCodeModel(modelName),
					AgentVersion:      version,
					Status:            "active",
				}
			})
			ev := parseOpenCodeEvent(id, msgSeq, timeCreated, rawData, sess)
			if ev.EventType == "raw" && msgType != "" {
				if strings.Contains(msgType, "user") {
					ev.EventType = "user_message"
					ev.Role = "user"
				} else if strings.Contains(msgType, "assistant") {
					ev.EventType = "assistant_message"
					ev.Role = "assistant"
				} else if strings.Contains(msgType, "tool") {
					ev.EventType = "tool_use"
				}
			}
			sess.Events = append(sess.Events, ev)
			return nil
		})
		if err != nil && !errors.Is(err, errPageFull) {
			return err
		}
		if n == 0 {
			return nil
		}
		if err := batch.emit(emit, cursorKey, next); err != nil {
			return err
		}
		if budget.limited {
			budget.remaining -= n
		}
		cur = next
		if n < limit && err == nil {
			return nil
		}
	}
}

// queryRows runs a query and calls fn per row, surfacing scan and iteration errors.
func queryRows(ctx context.Context, sqlDB *sql.DB, query string, args []any, fn func(*sql.Rows) error) error {
	rows, err := sqlDB.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func parseOpenCodeEvent(id string, seq, ts int64, rawData string, sess *api.IngestSession) api.IngestEvent {
	var rawMsg json.RawMessage
	if json.Valid([]byte(rawData)) {
		rawMsg = json.RawMessage(rawData)
	} else {
		b, _ := json.Marshal(map[string]any{"raw": rawData})
		rawMsg = b
	}

	occurred := parseTimeFlexible(ts)
	if occurred == nil {
		now := time.Now().UTC()
		occurred = &now
	}
	stretchTimes(sess, occurred)

	ev := api.IngestEvent{
		EventKey:     "oc:" + id,
		Sequence:     seq,
		EventType:    "raw",
		SourceOffset: seq,
		OccurredAt:   occurred,
		RawPayload:   rawMsg,
	}

	var obj map[string]any
	if json.Unmarshal(rawMsg, &obj) == nil {
		role := strFromMap(obj, "role")
		ev.Role = role
		if role == "user" {
			ev.EventType = "user_message"
		} else if role == "assistant" {
			ev.EventType = "assistant_message"
		}

		if m := strFromMap(obj, "modelID"); m != "" {
			ev.Model = m
			sess.ModelName = m
		} else if m := strFromMap(obj, "model"); m != "" {
			ev.Model = m
			sess.ModelName = m
		}

		if tokens, ok := obj["tokens"].(map[string]any); ok {
			ev.InputTokens = int64FromAny(tokens["input"])
			ev.OutputTokens = int64FromAny(tokens["output"])
			if cache, ok := tokens["cache"].(map[string]any); ok {
				ev.CacheReadTokens = int64FromAny(cache["read"])
				ev.CacheWriteTokens = int64FromAny(cache["write"])
			}
		}

		ev.ToolCalls = countBlocks(obj["content"], "tool")
		if txt := extractTextContent(obj["content"]); txt != "" {
			ev.ContentPreview = truncate(txt, 1000)
		} else if txt := strFromMap(obj, "text"); txt != "" {
			ev.ContentPreview = truncate(txt, 1000)
		} else if summary, ok := obj["summary"].(map[string]any); ok {
			ev.ContentPreview = truncate(strFromMap(summary, "title"), 1000)
		}
	}

	return ev
}

func extractOpenCodeModel(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			if id := strFromMap(obj, "id"); id != "" {
				return id
			}
		}
	}
	return raw
}
