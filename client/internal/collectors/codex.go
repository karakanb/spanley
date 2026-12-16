package collectors

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tracey-hq/tracey/client/internal/api"
	"github.com/tracey-hq/tracey/client/internal/config"
)

type CodexCollector struct{}

func (CodexCollector) Name() string { return "codex" }

func (c CodexCollector) Discover(opts Options) ([]SourceInfo, error) {
	home := resolveHome(opts)
	roots := []string{
		filepath.Join(home, ".codex", "sessions"),
		filepath.Join(home, ".codex", "archived_sessions"),
	}
	var sources []SourceInfo
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".jsonl") {
				return nil
			}
			info, statErr := d.Info()
			if statErr != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				return nil
			}
			sources = append(sources, SourceInfo{
				AgentType: c.Name(),
				Path:      p,
				SizeBytes: info.Size(),
				ModTime:   info.ModTime().UTC().Format("2006-01-02T15:04:05Z"),
			})
			return nil
		})
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].ModTime > sources[j].ModTime })
	return sources, nil
}

func (c CodexCollector) Collect(ctx context.Context, state *config.State, opts Options, emit Emit) error {
	sources, err := c.Discover(opts)
	if err != nil {
		return err
	}
	if opts.MaxFiles > 0 && len(sources) > opts.MaxFiles {
		sources = sources[:opts.MaxFiles]
	}
	for _, src := range sources {
		cursorKey := "codex:" + src.Path
		cur := state.Get(cursorKey)
		if cur.ByteOffset > 0 && cur.Tail == "" && cur.SeenSize == 0 && cur.ModTimeNano == 0 {
			cur, err = primeCodexCursor(src.Path, cur)
			if err != nil {
				return fmt.Errorf("read previous usage from %s: %w", src.Path, err)
			}
		}
		if err := eachJSONLChunkFrom(ctx, cur, cursorKey, src.Path, opts, emit, func(chunk jsonlChunk) Unit {
			return c.parseChunk(src, cursorKey, chunk)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (c CodexCollector) parseChunk(src SourceInfo, cursorKey string, chunk jsonlChunk) Unit {
	lines, cur, nextCur := chunk.Lines, chunk.From, chunk.Next

	defaultID := cur.SessionID
	if defaultID == "" {
		defaultID = extractCodexSessionIDFromPath(src.Path)
	}
	sess := api.IngestSession{
		AgentType:         c.Name(),
		ExternalSessionID: defaultID,
		SourcePath:        src.Path,
		Status:            "active",
	}

	sessionNamed := cur.SessionID != ""

	// Rollouts with canonical `token_usage_record` rows (one per API response, written before the matching
	// `event_msg:token_count`) take their tokens from those, and token_count lines count nothing. Older
	// rollouts only have token_count, whose totals are cumulative: each line counts its delta from the
	// previous one. Both facts carry over in the cursor, so a rollout read in several pieces (across syncs or
	// chunks) counts exactly what a single read would.
	hasUsageRecords := cur.UsageRecords
	if !hasUsageRecords {
		for _, ln := range lines {
			if bytes.Contains(ln.Raw, []byte(`"token_usage_record"`)) {
				var probe struct {
					Type string `json:"type"`
				}
				if json.Unmarshal(ln.Raw, &probe) == nil && probe.Type == "token_usage_record" {
					hasUsageRecords = true
					break
				}
			}
		}
	}
	prevTotalIn, prevTotalOut, prevTotalCacheRead, prevTotalCacheWrite := cur.Totals[0], cur.Totals[1], cur.Totals[2], cur.Totals[3]

	for _, ln := range lines {
		var obj map[string]any
		if err := json.Unmarshal(ln.Raw, &obj); err != nil {
			continue
		}

		rawType := strFromMap(obj, "type")
		payload, _ := obj["payload"].(map[string]any)
		ev := api.IngestEvent{
			EventKey:     fmt.Sprintf("off:%d", ln.Offset),
			Sequence:     ln.LineNumber,
			EventType:    "raw",
			SourceOffset: ln.Offset,
			OccurredAt:   parseTimeFlexible(obj["timestamp"]),
			RawPayload:   ln.Raw,
		}

		switch rawType {
		case "session_meta":
			ev.EventType = "system"
			ev.Role = "system"
			// A spawned sub-agent's rollout replays its parent's session_meta after its own, so the first one names the file.
			if sid := strFromMap(payload, "id"); sid != "" && !sessionNamed {
				sess.ExternalSessionID = sid
				sessionNamed = true
			}
			if cwd := strFromMap(payload, "cwd"); cwd != "" {
				sess.WorkingDirectory = cwd
				sess.ProjectName = deriveProjectName(cwd, "")
			}
			if ver := strFromMap(payload, "cli_version"); ver != "" {
				sess.AgentVersion = ver
			}
			if git, ok := payload["git"].(map[string]any); ok {
				if br := strFromMap(git, "branch"); br != "" {
					sess.GitBranch = br
				}
				if repo := strFromMap(git, "repository_url"); repo != "" {
					sess.GitRepo = repo
				}
			}
			ev.ContentPreview = fmt.Sprintf("Codex session started in %s", sess.WorkingDirectory)

		case "turn_context":
			ev.EventType = "system"
			if m := strFromMap(payload, "model"); m != "" {
				sess.ModelName = m
				ev.Model = m
			}
			if cwd := strFromMap(payload, "cwd"); cwd != "" && sess.WorkingDirectory == "" {
				sess.WorkingDirectory = cwd
				sess.ProjectName = deriveProjectName(cwd, "")
			}

		case "response_item":
			pType := strFromMap(payload, "type")
			switch pType {
			case "message":
				role := strFromMap(payload, "role")
				ev.Role = role
				ev.ContentPreview = truncate(extractTextContent(payload["content"]), 1000)
				if role == "user" {
					ev.EventType = "user_message"
					if sess.Title == "" && !isCodexSystemPreamble(ev.ContentPreview) {
						sess.Title = truncate(ev.ContentPreview, 120)
					}
				} else {
					ev.EventType = "assistant_message"
				}
			case "reasoning":
				ev.EventType = "thinking"
				ev.Role = "assistant"
				ev.ContentPreview = truncate(extractTextContent(payload["summary"]), 1000)
			case "function_call", "custom_tool_call", "web_search_call":
				ev.EventType = "tool_use"
				ev.Role = "assistant"
				ev.ToolName = strFromMap(payload, "name")
				if ev.ToolName == "" {
					ev.ToolName = pType
				}
				args := strFromMap(payload, "arguments")
				if args == "" {
					args = strFromMap(payload, "input")
				}
				ev.ContentPreview = truncate(args, 1000)
			case "function_call_output", "custom_tool_call_output":
				ev.EventType = "tool_result"
				ev.Role = "tool"
				ev.ContentPreview = truncate(strFromMap(payload, "output"), 1000)
			}

		case "token_usage_record":
			ev.EventType = "token_usage"
			if m := strFromMap(payload, "model"); m != "" {
				ev.Model = m
				sess.ModelName = m
			}
			// Use per-response `usage` (not cumulative `thread_token_usage` / `turn_token_usage`).
			if usage, ok := payload["usage"].(map[string]any); ok {
				assignNormalizedCodexTokens(&ev, usage)
			}

		case "event_msg":
			pType := strFromMap(payload, "type")
			if pType == "token_count" {
				ev.EventType = "token_usage"
				// Skip redundant token_count heartbeats when canonical token_usage_record rows exist;
				// otherwise compute positive delta from cumulative `total_token_usage` to avoid 3-5x duplication.
				if !hasUsageRecords {
					if info, ok := payload["info"].(map[string]any); ok {
						if tot, ok := info["total_token_usage"].(map[string]any); ok {
							totIn := int64FromAny(tot["input_tokens"])
							totOut := int64FromAny(tot["output_tokens"])
							totCR := int64FromAny(tot["cached_input_tokens"])
							totCW := int64FromAny(tot["cache_write_input_tokens"])
							if totIn > prevTotalIn || totOut > prevTotalOut || totCR > prevTotalCacheRead || totCW > prevTotalCacheWrite {
								dIn := max(totIn-prevTotalIn, 0)
								dOut := max(totOut-prevTotalOut, 0)
								dCR := max(totCR-prevTotalCacheRead, 0)
								dCW := max(totCW-prevTotalCacheWrite, 0)
								ev.InputTokens = max(dIn-dCR-dCW, 0)
								ev.OutputTokens = dOut
								ev.CacheReadTokens = dCR
								ev.CacheWriteTokens = dCW
								prevTotalIn = totIn
								prevTotalOut = totOut
								prevTotalCacheRead = totCR
								prevTotalCacheWrite = totCW
							}
						}
					}
				}
			} else {
				ev.EventType = "system"
				ev.ContentPreview = pType
			}
		}

		stretchTimes(&sess, ev.OccurredAt)

		sess.Events = append(sess.Events, ev)
	}

	fallbackTimes(&sess, src.ModTime)
	nextCur.SessionID = sess.ExternalSessionID
	nextCur.UsageRecords = hasUsageRecords
	nextCur.Totals = [4]int64{prevTotalIn, prevTotalOut, prevTotalCacheRead, prevTotalCacheWrite}
	return Unit{Session: &sess, CursorKey: cursorKey, Cursor: nextCur}
}

// primeCodexCursor fills in, for a cursor saved before they were tracked, whether the rollout has usage
// records and its last cumulative token_count totals up to the cursor, so the next lines count only their
// deltas instead of the whole history again.
func primeCodexCursor(path string, cur config.FileCursor) (config.FileCursor, error) {
	f, err := os.Open(path)
	if err != nil {
		return cur, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(io.LimitReader(f, cur.ByteOffset), 256*1024)
	for {
		line, err := readTraceLine(r, maxTraceLineBytes)
		if err != nil && err != io.EOF {
			return cur, err
		}
		if bytes.Contains(line, []byte(`"token_usage_record"`)) {
			cur.UsageRecords = true
		} else if bytes.Contains(line, []byte(`"total_token_usage"`)) {
			var obj struct {
				Payload struct {
					Info struct {
						Total map[string]any `json:"total_token_usage"`
					} `json:"info"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &obj) == nil && obj.Payload.Info.Total != nil {
				tot := obj.Payload.Info.Total
				in, out := int64FromAny(tot["input_tokens"]), int64FromAny(tot["output_tokens"])
				cr, cw := int64FromAny(tot["cached_input_tokens"]), int64FromAny(tot["cache_write_input_tokens"])
				// Mirror the collector: totals only move forward.
				if in > cur.Totals[0] || out > cur.Totals[1] || cr > cur.Totals[2] || cw > cur.Totals[3] {
					cur.Totals = [4]int64{in, out, cr, cw}
				}
			}
		}
		if err != nil {
			return cur, nil
		}
	}
}

// assignNormalizedCodexTokens separates OpenAI's inclusive input_tokens into uncached input + cache_read + cache_write
// so token counts and cost math match Anthropic and Google conventions apples-to-apples.
func assignNormalizedCodexTokens(ev *api.IngestEvent, usage map[string]any) {
	totalIn := int64FromAny(usage["input_tokens"])
	cacheRead := int64FromAny(usage["cached_input_tokens"])
	cacheWrite := int64FromAny(usage["cache_write_input_tokens"])
	uncachedIn := max(totalIn-cacheRead-cacheWrite, 0)

	ev.InputTokens = uncachedIn
	ev.OutputTokens = int64FromAny(usage["output_tokens"])
	ev.CacheReadTokens = cacheRead
	ev.CacheWriteTokens = cacheWrite
}

func isCodexSystemPreamble(preview string) bool {
	p := strings.TrimSpace(preview)
	return p == "" ||
		strings.HasPrefix(p, "<environment_context>") ||
		strings.HasPrefix(p, "# AGENTS.md") ||
		strings.HasPrefix(p, "<permissions ") ||
		strings.HasPrefix(p, "<collaboration_mode>")
}

// extractCodexSessionIDFromPath extracts the canonical UUID from Codex rollout filenames
// like "rollout-2026-12-14T16-38-19-01a274c6-9075-7ff0-9ee6-5e29ac4be13b.jsonl"
// so incremental continuations after line 1 (session_meta) always resolve to the same session ID.
func extractCodexSessionIDFromPath(p string) string {
	base := strings.TrimSuffix(filepath.Base(p), ".jsonl")
	// Format: rollout-YYYY-MM-DDTHH-MM-SS-<uuid> (prefix length = len("rollout-2026-12-14T16-38-19-") = 28)
	if strings.HasPrefix(base, "rollout-") && len(base) > 28 && base[18] == 'T' && base[27] == '-' {
		return base[28:]
	}
	return base
}
