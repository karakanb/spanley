package collectors

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/config"
)

type SourceInfo struct {
	AgentType string `json:"agent_type"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	ModTime   string `json:"mod_time"`
}

type Options struct {
	HomeDir       string
	MaxFiles      int
	MaxEventsFile int
	RedactSecrets bool
	DryRun        bool
}

// Unit is one piece of collected work: new events of one session, read from one source, and the source's
// cursor after them. The uploader commits the cursor only once the server acknowledged all of the events, so
// a failed upload or a crash re-reads them on the next sync instead of losing them.
type Unit struct {
	Session   *api.IngestSession // nil or without events when only the cursor moved
	CursorKey string
	Cursor    config.FileCursor
}

// Emit hands a unit to the uploader; an error stops the collector, leaving later cursors where they were.
type Emit func(Unit) error

type Collector interface {
	Name() string
	Discover(opts Options) ([]SourceInfo, error)
	// Collect reads what is new since the saved cursors in bounded chunks and emits each chunk as a Unit.
	// It never writes to state itself.
	Collect(ctx context.Context, state *config.State, opts Options, emit Emit) error
}

type JSONLLine struct {
	Offset     int64
	LineNumber int64
	Raw        json.RawMessage
}

// ChunkBytes bounds how much of a trace file is read into one Unit, which bounds the daemon's memory: a
// backfill of gigabytes of transcripts streams through in pieces of this size.
const ChunkBytes = 8 << 20

// A single line may exceed ChunkBytes, but can never fit in a request
// beyond the server's large-event limit. Bound even unterminated lines.
const maxTraceLineBytes = 64 << 20

func readTraceLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) > limit {
			return nil, fmt.Errorf("trace line exceeds %d bytes", limit)
		}
		line = append(line, part...)
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}

const tailLen = 32

// jsonlChunk is one bounded read of a JSONL file.
type jsonlChunk struct {
	Lines []JSONLLine
	// From is the cursor the chunk starts at. When the file was truncated or rewritten its per-file carried
	// state (token totals, last message id or model) is cleared and reading restarts at the top.
	From config.FileCursor
	// Next is the cursor after the chunk; it keeps From's carried state for the collector to update.
	Next config.FileCursor
	// Changed is false when the file is exactly as it was at the last read (Next == From).
	Changed bool
	// More is true when the chunk stopped at its byte or line budget with more complete lines left to read.
	More bool
}

// readJSONLChunk reads complete, newline-terminated lines from the cursor, up to maxBytes (and maxLines when
// positive). A half-written last line is left for the next read.
func readJSONLChunk(path string, cur config.FileCursor, maxLines int, maxBytes int64) (jsonlChunk, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return jsonlChunk{From: cur, Next: cur}, err
	}
	if !info.Mode().IsRegular() {
		return jsonlChunk{From: cur, Next: cur}, errors.New("expected a regular trace file")
	}
	size, mtime := info.Size(), info.ModTime().UnixNano()
	if cur.SeenSize == size && cur.ModTimeNano == mtime && cur.SeenSize > 0 {
		return jsonlChunk{From: cur, Next: cur}, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return jsonlChunk{From: cur, Next: cur}, err
	}
	defer f.Close()

	from := cur
	if from.ByteOffset > size || !tailMatches(f, from) {
		from = config.FileCursor{SessionID: cur.SessionID}
	}

	next := from
	next.SeenSize, next.ModTimeNano, next.ModTimeUnix = size, mtime, info.ModTime().Unix()
	chunk := jsonlChunk{From: from, Next: next, Changed: true}
	if from.ByteOffset == size {
		fillTail(f, &chunk.Next)
		return chunk, nil
	}
	if _, err := f.Seek(from.ByteOffset, io.SeekStart); err != nil {
		return chunk, err
	}

	reader := bufio.NewReaderSize(f, 256*1024)
	curOffset, curLine := from.ByteOffset, from.LineNumber
	var lastLine []byte
	for {
		if (maxLines > 0 && len(chunk.Lines) >= maxLines) || (maxBytes > 0 && curOffset-from.ByteOffset >= maxBytes) {
			chunk.More = curOffset < size
			break
		}
		rawBytes, err := readTraceLine(reader, maxTraceLineBytes)
		if err != nil && err != io.EOF {
			return chunk, err
		}
		if len(rawBytes) == 0 || (err == io.EOF && !bytes.HasSuffix(rawBytes, []byte{'\n'})) {
			break // nothing more, or the agent is still writing the last line
		}
		lineStart := curOffset
		curOffset += int64(len(rawBytes))
		curLine++
		lastLine = rawBytes

		if trimmed := bytes.TrimSpace(rawBytes); len(trimmed) > 0 && json.Valid(trimmed) {
			chunk.Lines = append(chunk.Lines, JSONLLine{Offset: lineStart, LineNumber: curLine, Raw: json.RawMessage(trimmed)})
		}
		if err != nil {
			break
		}
	}

	chunk.Next.ByteOffset, chunk.Next.LineNumber = curOffset, curLine
	if lastLine != nil {
		chunk.Next.Tail = tailHex(lastLine)
	} else {
		fillTail(f, &chunk.Next)
	}
	if chunk.More {
		// Only a fully read file may be skipped by size and mtime.
		chunk.Next.SeenSize, chunk.Next.ModTimeNano = 0, 0
	}
	return chunk, nil
}

// fillTail records the tail of a cursor saved before tails were recorded.
func fillTail(f *os.File, cur *config.FileCursor) {
	if cur.Tail != "" || cur.ByteOffset == 0 {
		return
	}
	n := min(int64(tailLen), cur.ByteOffset)
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, cur.ByteOffset-n); err == nil {
		cur.Tail = hex.EncodeToString(buf)
	}
}

func tailHex(line []byte) string {
	if len(line) > tailLen {
		line = line[len(line)-tailLen:]
	}
	return hex.EncodeToString(line)
}

// tailMatches reports whether the bytes before the cursor are still the ones it was taken after.
func tailMatches(f *os.File, cur config.FileCursor) bool {
	if cur.ByteOffset == 0 || cur.Tail == "" {
		return true // nothing read yet, or a cursor saved before tails were recorded
	}
	want, err := hex.DecodeString(cur.Tail)
	if err != nil || int64(len(want)) > cur.ByteOffset {
		return true
	}
	got := make([]byte, len(want))
	if _, err := f.ReadAt(got, cur.ByteOffset-int64(len(want))); err != nil {
		return false
	}
	return bytes.Equal(got, want)
}

// eachJSONLChunk reads a file from its saved cursor chunk by chunk and calls fn for each chunk with new
// lines, then emits a cursor-only Unit when the file changed without adding lines (so its new size and
// mtime are remembered and it is skipped cheaply next time).
func eachJSONLChunk(ctx context.Context, state *config.State, key, path string, opts Options, emit Emit, parse func(jsonlChunk) Unit) error {
	return eachJSONLChunkFrom(ctx, state.Get(key), key, path, opts, emit, parse)
}

func eachJSONLChunkFrom(ctx context.Context, cur config.FileCursor, key, path string, opts Options, emit Emit, parse func(jsonlChunk) Unit) error {
	remaining := opts.MaxEventsFile
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk, err := readJSONLChunk(path, cur, remaining, ChunkBytes)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("read %s: %w", path, err)
		}
		if !chunk.Changed {
			return nil
		}
		unit := Unit{CursorKey: key, Cursor: chunk.Next}
		if len(chunk.Lines) > 0 {
			unit = parse(chunk)
		} else if chunk.Next == cur {
			return nil
		}
		if err := emit(unit); err != nil {
			return err
		}
		if remaining > 0 && unit.Session != nil {
			remaining -= len(unit.Session.Events)
			if remaining <= 0 {
				return nil
			}
		}
		if !chunk.More {
			return nil
		}
		cur = unit.Cursor
	}
}

// ReadIncrementalJSONL reads all complete JSON lines appended since the cursor (up to maxLines when positive).
func ReadIncrementalJSONL(path string, cursor config.FileCursor, maxLines int) ([]JSONLLine, config.FileCursor, error) {
	chunk, err := readJSONLChunk(path, cursor, maxLines, 0)
	return chunk.Lines, chunk.Next, err
}

// Gather runs one collector and returns what it emitted merged per session, committing each cursor to state
// as it goes (unless opts.DryRun). It holds everything in memory, so it is meant for tests and small reads;
// the daemon streams units to the server instead.
func Gather(ctx context.Context, col Collector, state *config.State, opts Options) ([]api.IngestSession, error) {
	var out []api.IngestSession
	index := map[string]int{}
	err := col.Collect(ctx, state, opts, func(u Unit) error {
		if u.Session != nil && len(u.Session.Events) > 0 {
			id := u.Session.AgentType + "\x00" + u.Session.ExternalSessionID + "\x00" + u.Session.SourcePath
			if i, ok := index[id]; ok {
				mergeSession(&out[i], u.Session)
			} else {
				index[id] = len(out)
				out = append(out, *u.Session)
			}
		}
		if !opts.DryRun && u.CursorKey != "" {
			state.Set(u.CursorKey, u.Cursor)
		}
		return nil
	})
	return out, err
}

// mergeSession folds a later chunk of the same session into dst: events append, metadata follows the
// latest non-empty value, and the time range widens.
func mergeSession(dst, src *api.IngestSession) {
	dst.Events = append(dst.Events, src.Events...)
	for _, f := range []struct {
		d *string
		s string
	}{
		{&dst.Title, src.Title}, {&dst.WorkingDirectory, src.WorkingDirectory}, {&dst.ProjectName, src.ProjectName},
		{&dst.GitRepo, src.GitRepo}, {&dst.GitBranch, src.GitBranch}, {&dst.ModelName, src.ModelName},
		{&dst.AgentVersion, src.AgentVersion},
	} {
		if f.s != "" {
			*f.d = f.s
		}
	}
	if src.StartedAt != nil && (dst.StartedAt == nil || src.StartedAt.Before(*dst.StartedAt)) {
		dst.StartedAt = src.StartedAt
	}
	if src.LastActivityAt != nil && (dst.LastActivityAt == nil || src.LastActivityAt.After(*dst.LastActivityAt)) {
		dst.LastActivityAt = src.LastActivityAt
	}
}

// stretchTimes widens the session's time range to cover t.
func stretchTimes(sess *api.IngestSession, t *time.Time) {
	if t == nil {
		return
	}
	if sess.StartedAt == nil || t.Before(*sess.StartedAt) {
		c := *t
		sess.StartedAt = &c
	}
	if sess.LastActivityAt == nil || t.After(*sess.LastActivityAt) {
		c := *t
		sess.LastActivityAt = &c
	}
}

// fallbackTimes dates a session with no timestamped events by its file's mtime.
func fallbackTimes(sess *api.IngestSession, modTime string) {
	if sess.LastActivityAt != nil {
		return
	}
	if modT := parseTimeFlexible(modTime); modT != nil {
		sess.LastActivityAt = modT
		if sess.StartedAt == nil {
			sess.StartedAt = modT
		}
	}
}

func resolveHome(opts Options) string {
	if opts.HomeDir != "" {
		return opts.HomeDir
	}
	h, _ := os.UserHomeDir()
	return h
}

func parseTimeFlexible(v any) *time.Time {
	switch t := v.(type) {
	case string:
		t = strings.TrimSpace(t)
		if t == "" {
			return nil
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, t); err == nil {
				u := parsed.UTC()
				return &u
			}
		}
	case float64:
		if t > 1e12 {
			u := time.UnixMilli(int64(t)).UTC()
			return &u
		}
		if t > 1e9 {
			u := time.Unix(int64(t), 0).UTC()
			return &u
		}
	case int64:
		if t > 1e12 {
			u := time.UnixMilli(t).UTC()
			return &u
		}
		if t > 1e9 {
			u := time.Unix(t, 0).UTC()
			return &u
		}
	}
	return nil
}

func extractTextContent(v any) string {
	switch c := v.(type) {
	case string:
		return strings.TrimSpace(c)
	case []any:
		var parts []string
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok && strings.TrimSpace(txt) != "" {
					parts = append(parts, strings.TrimSpace(txt))
				} else if name, ok := m["name"].(string); ok && name != "" {
					parts = append(parts, fmt.Sprintf("[tool:%s]", name))
				} else if content, ok := m["content"].(string); ok && strings.TrimSpace(content) != "" {
					parts = append(parts, strings.TrimSpace(content))
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func int64FromAny(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		v, _ := n.Int64()
		return v
	}
	return 0
}

func strFromMap(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func deriveProjectName(cwd, fallback string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd != "" {
		base := filepath.Base(strings.TrimRight(cwd, "/\\"))
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return fallback
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max-1] + "…"
}

// subagentTranscript recognises Claude sub-agent transcripts, which live at
// <parent-dir>/<session-id>/subagents/agent-<id>.jsonl. Their lines carry the parent's sessionId, so their
// events join the parent session; byte offsets only identify a line within one file, so their event keys
// are namespaced by the agent file to keep them from colliding with the parent's.
func subagentTranscript(path string) (stem, parentDir string, ok bool) {
	dir := filepath.Dir(path)
	if filepath.Base(dir) != "subagents" {
		return "", "", false
	}
	return strings.TrimSuffix(filepath.Base(path), ".jsonl"), filepath.Dir(filepath.Dir(dir)), true
}

func eventKey(prefix string, offset int64) string {
	if prefix == "" {
		return fmt.Sprintf("off:%d", offset)
	}
	return fmt.Sprintf("%s:off:%d", prefix, offset)
}

// countBlocks counts the content blocks of one type in a message's content array (several tool calls can share a line).
func countBlocks(content any, blockType string) int {
	blocks, _ := content.([]any)
	n := 0
	for _, b := range blocks {
		if bm, ok := b.(map[string]any); ok && strFromMap(bm, "type") == blockType {
			n++
		}
	}
	return n
}

// Count increases in a streamed response on the block where they arrive. This
// keeps event totals independent of chunk boundaries, retries and sync timing.
type usageOnce struct {
	lastID string
	totals [4]int64
}

func newUsageOnce(cur config.FileCursor) *usageOnce {
	return &usageOnce{lastID: cur.LastID, totals: cur.Totals}
}

func (u *usageOnce) apply(msgID string, ev *api.IngestEvent) {
	if msgID == "" {
		return
	}
	if msgID != u.lastID {
		u.lastID = msgID
		u.totals = [4]int64{}
	}
	for i, v := range []*int64{&ev.InputTokens, &ev.OutputTokens, &ev.CacheReadTokens, &ev.CacheWriteTokens} {
		total := max(u.totals[i], *v)
		*v = total - u.totals[i]
		u.totals[i] = total
	}
}
