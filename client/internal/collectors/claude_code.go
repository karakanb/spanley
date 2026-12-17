package collectors

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/config"
)

type ClaudeCodeCollector struct{}

func (ClaudeCodeCollector) Name() string { return "claude_code" }

func (c ClaudeCodeCollector) Discover(opts Options) ([]SourceInfo, error) {
	root := filepath.Join(resolveHome(opts), ".claude", "projects")
	var sources []SourceInfo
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
	sort.Slice(sources, func(i, j int) bool { return sources[i].ModTime > sources[j].ModTime })
	return sources, nil
}

func (c ClaudeCodeCollector) Collect(ctx context.Context, state *config.State, opts Options, emit Emit) error {
	sources, err := c.Discover(opts)
	if err != nil {
		return err
	}
	if opts.MaxFiles > 0 && len(sources) > opts.MaxFiles {
		sources = sources[:opts.MaxFiles]
	}
	for _, src := range sources {
		cursorKey := "claude_code:" + src.Path
		if err := eachJSONLChunk(ctx, state, cursorKey, src.Path, opts, emit, func(chunk jsonlChunk) Unit {
			return c.parseChunk(src, cursorKey, chunk)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (c ClaudeCodeCollector) parseChunk(src SourceInfo, cursorKey string, chunk jsonlChunk) Unit {
	lines, nextCur := chunk.Lines, chunk.Next
	usage := newUsageOnce(chunk.From)

	keyPrefix, _, _ := subagentTranscript(src.Path)

	sess := api.IngestSession{
		AgentType:         c.Name(),
		ExternalSessionID: chunk.From.SessionID,
		SourcePath:        src.Path,
		Status:            "active",
	}

	if sess.ExternalSessionID == "" {
		sess.ExternalSessionID = strings.TrimSuffix(filepath.Base(src.Path), ".jsonl")
	}
	for _, ln := range lines {
		var obj map[string]any
		if err := json.Unmarshal(ln.Raw, &obj); err != nil {
			continue
		}

		if sid := strFromMap(obj, "sessionId"); sid != "" {
			sess.ExternalSessionID = sid
		}
		if cwd := strFromMap(obj, "cwd"); cwd != "" && sess.WorkingDirectory == "" {
			sess.WorkingDirectory = cwd
			sess.ProjectName = deriveProjectName(cwd, "")
		}
		if branch := strFromMap(obj, "gitBranch"); branch != "" {
			sess.GitBranch = branch
		}
		if ver := strFromMap(obj, "version"); ver != "" {
			sess.AgentVersion = ver
		}

		rawType := strFromMap(obj, "type")
		if rawType == "ai-title" || rawType == "summary" {
			if title := strFromMap(obj, "aiTitle"); title != "" {
				sess.Title = title
			} else if title := strFromMap(obj, "summary"); title != "" {
				sess.Title = title
			}
		}

		ev := api.IngestEvent{
			EventKey:     eventKey(keyPrefix, ln.Offset),
			Sequence:     ln.LineNumber,
			EventType:    "raw",
			SourceOffset: ln.Offset,
			OccurredAt:   parseTimeFlexible(obj["timestamp"]),
			RawPayload:   ln.Raw,
		}

		if msg, ok := obj["message"].(map[string]any); ok {
			ev.Role = strFromMap(msg, "role")
			ev.Model = strFromMap(msg, "model")
			if ev.Model != "" {
				sess.ModelName = ev.Model
			}

			if usage, ok := msg["usage"].(map[string]any); ok {
				ev.InputTokens = int64FromAny(usage["input_tokens"])
				ev.OutputTokens = int64FromAny(usage["output_tokens"])
				ev.CacheReadTokens = int64FromAny(usage["cache_read_input_tokens"])
				ev.CacheWriteTokens = int64FromAny(usage["cache_creation_input_tokens"])
			}

			// Inspect content blocks for tool calls / thinking / text.
			ev.ToolCalls = countBlocks(msg["content"], "tool_use")
			if blocks, ok := msg["content"].([]any); ok {
				for _, b := range blocks {
					bm, ok := b.(map[string]any)
					if !ok {
						continue
					}
					switch strFromMap(bm, "type") {
					case "tool_use":
						ev.EventType = "tool_use"
						ev.ToolName = strFromMap(bm, "name")
					case "tool_result":
						if ev.EventType == "raw" {
							ev.EventType = "tool_result"
						}
					case "thinking":
						if ev.EventType == "raw" {
							ev.EventType = "thinking"
						}
					}
				}
			}
			ev.ContentPreview = truncate(extractTextContent(msg["content"]), 1000)
		}

		if ev.EventType == "raw" {
			switch rawType {
			case "user":
				ev.EventType = "user_message"
				if ev.Role == "" {
					ev.Role = "user"
				}
			case "assistant":
				ev.EventType = "assistant_message"
				if ev.Role == "" {
					ev.Role = "assistant"
				}
			case "system":
				ev.EventType = "system"
				ev.Role = "system"
			}
		}

		stretchTimes(&sess, ev.OccurredAt)

		if msg, ok := obj["message"].(map[string]any); ok {
			usage.apply(strFromMap(msg, "id"), &ev)
		}
		sess.Events = append(sess.Events, ev)
	}
	nextCur.SessionID = sess.ExternalSessionID
	nextCur.LastID, nextCur.Totals = usage.lastID, usage.totals
	fallbackTimes(&sess, src.ModTime)
	return Unit{Session: &sess, CursorKey: cursorKey, Cursor: nextCur}
}
