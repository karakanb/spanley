package collectors

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/config"
)

type ClaudeCoworkCollector struct{}

func (ClaudeCoworkCollector) Name() string { return "claude_cowork" }

func coworkBaseDirs(opts Options) []string {
	home := resolveHome(opts)
	dirs := []string{
		filepath.Join(home, "Library", "Application Support", "Claude", "local-agent-mode-sessions"),
		filepath.Join(home, "Library", "Application Support", "Claude", "claude-code-sessions"),
		filepath.Join(home, ".config", "Claude", "local-agent-mode-sessions"),
	}
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			dirs = append(dirs, filepath.Join(appData, "Claude", "local-agent-mode-sessions"))
		}
	}
	return dirs
}

func (c ClaudeCoworkCollector) Discover(opts Options) ([]SourceInfo, error) {
	var sources []SourceInfo
	for _, root := range coworkBaseDirs(opts) {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if d.Name() != "audit.jsonl" && !strings.HasSuffix(d.Name(), ".jsonl") {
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

func (c ClaudeCoworkCollector) Collect(ctx context.Context, state *config.State, opts Options, emit Emit) error {
	sources, err := c.Discover(opts)
	if err != nil {
		return err
	}
	if opts.MaxFiles > 0 && len(sources) > opts.MaxFiles {
		sources = sources[:opts.MaxFiles]
	}
	for _, src := range sources {
		cursorKey := "claude_cowork:" + src.Path
		if err := eachJSONLChunk(ctx, state, cursorKey, src.Path, opts, emit, func(chunk jsonlChunk) Unit {
			return c.parseChunk(src, cursorKey, chunk)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (c ClaudeCoworkCollector) parseChunk(src SourceInfo, cursorKey string, chunk jsonlChunk) Unit {
	lines, nextCur := chunk.Lines, chunk.Next
	usage := newUsageOnce(chunk.From)

	// Sibling metadata JSON sits beside the session folder: .../local_<id>.json
	sessionDir := filepath.Dir(src.Path)
	keyPrefix, parentDir, isSubagent := subagentTranscript(src.Path)
	if isSubagent {
		sessionDir = parentDir
	}
	sessionID := filepath.Base(sessionDir)
	metaPath := sessionDir + ".json"

	sess := api.IngestSession{
		AgentType:         c.Name(),
		ExternalSessionID: sessionID,
		SourcePath:        src.Path,
		Status:            "active",
	}

	if metaBytes, err := os.ReadFile(metaPath); err == nil {
		var meta map[string]any
		if json.Unmarshal(metaBytes, &meta) == nil {
			if sid := strFromMap(meta, "sessionId"); sid != "" {
				sess.ExternalSessionID = sid
			}
			if title := strFromMap(meta, "title"); title != "" {
				sess.Title = title
			}
			if cwd := strFromMap(meta, "cwd"); cwd != "" {
				sess.WorkingDirectory = cwd
				sess.ProjectName = deriveProjectName(cwd, "")
			}
			if folders, ok := meta["userSelectedFolders"].([]any); ok && len(folders) > 0 && sess.WorkingDirectory == "" {
				if f0, ok := folders[0].(string); ok {
					sess.WorkingDirectory = f0
					sess.ProjectName = deriveProjectName(f0, "")
				}
			}
			if model := strFromMap(meta, "model"); model != "" {
				sess.ModelName = model
			}
			if t := parseTimeFlexible(meta["createdAt"]); t != nil {
				sess.StartedAt = t
			}
			if t := parseTimeFlexible(meta["lastActivityAt"]); t != nil {
				sess.LastActivityAt = t
			}
		}
	}

	for _, ln := range lines {
		var obj map[string]any
		if err := json.Unmarshal(ln.Raw, &obj); err != nil {
			continue
		}

		ev := api.IngestEvent{
			EventKey:     eventKey(keyPrefix, ln.Offset),
			Sequence:     ln.LineNumber,
			EventType:    "raw",
			SourceOffset: ln.Offset,
			OccurredAt:   parseTimeFlexible(obj["timestamp"]),
			RawPayload:   ln.Raw,
		}
		if ev.OccurredAt == nil {
			ev.OccurredAt = parseTimeFlexible(obj["_audit_timestamp"])
		}
		if ev.OccurredAt == nil {
			ev.OccurredAt = parseTimeFlexible(obj["created_at"])
		}

		rawType := strFromMap(obj, "type")
		switch rawType {
		case "user", "user_message":
			ev.EventType = "user_message"
			ev.Role = "user"
		case "assistant", "assistant_message":
			ev.EventType = "assistant_message"
			ev.Role = "assistant"
		case "tool_use":
			ev.EventType = "tool_use"
			ev.Role = "assistant"
			ev.ToolName = strFromMap(obj, "name")
		case "tool_result":
			ev.EventType = "tool_result"
		default:
			if rawType != "" {
				ev.EventType = "system"
			}
		}

		if msg, ok := obj["message"].(map[string]any); ok {
			if r := strFromMap(msg, "role"); r != "" {
				ev.Role = r
			}
			if m := strFromMap(msg, "model"); m != "" {
				ev.Model = m
				sess.ModelName = m
			}
			if usage, ok := msg["usage"].(map[string]any); ok {
				ev.InputTokens = int64FromAny(usage["input_tokens"])
				ev.OutputTokens = int64FromAny(usage["output_tokens"])
				ev.CacheReadTokens = int64FromAny(usage["cache_read_input_tokens"])
				ev.CacheWriteTokens = int64FromAny(usage["cache_creation_input_tokens"])
			}
			ev.ContentPreview = truncate(extractTextContent(msg["content"]), 1000)
			ev.ToolCalls = countBlocks(msg["content"], "tool_use")
		}
		if ev.ContentPreview == "" {
			ev.ContentPreview = truncate(extractTextContent(obj["content"]), 1000)
		}

		stretchTimes(&sess, ev.OccurredAt)

		if msg, ok := obj["message"].(map[string]any); ok {
			usage.apply(strFromMap(msg, "id"), &ev)
		}
		sess.Events = append(sess.Events, ev)
	}
	nextCur.LastID, nextCur.Totals = usage.lastID, usage.totals
	fallbackTimes(&sess, src.ModTime)
	return Unit{Session: &sess, CursorKey: cursorKey, Cursor: nextCur}
}
