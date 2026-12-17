package collectors

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/config"
)

type AntigravityCollector struct{}

func (AntigravityCollector) Name() string { return "antigravity" }

func antigravityBrainDirs(opts Options) []string {
	home := resolveHome(opts)
	return []string{
		filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
		filepath.Join(home, ".gemini", "antigravity", "brain"),
	}
}

func (c AntigravityCollector) Discover(opts Options) ([]SourceInfo, error) {
	var sources []SourceInfo
	for _, root := range antigravityBrainDirs(opts) {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(root, e.Name(), ".system_generated", "logs", "transcript.jsonl")
			info, statErr := os.Lstat(p)
			if statErr != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				continue
			}
			sources = append(sources, SourceInfo{
				AgentType: c.Name(),
				Path:      p,
				SizeBytes: info.Size(),
				ModTime:   info.ModTime().UTC().Format("2006-01-02T15:04:05Z"),
			})
		}
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].ModTime > sources[j].ModTime })
	return sources, nil
}

func (c AntigravityCollector) Collect(ctx context.Context, state *config.State, opts Options, emit Emit) error {
	sources, err := c.Discover(opts)
	if err != nil {
		return err
	}
	if opts.MaxFiles > 0 && len(sources) > opts.MaxFiles {
		sources = sources[:opts.MaxFiles]
	}
	for _, src := range sources {
		cursorKey := "antigravity:" + src.Path
		var generations map[usageKey][]string // loaded on the first response whose transcript line has no model
		if err := eachJSONLChunk(ctx, state, cursorKey, src.Path, opts, emit, func(chunk jsonlChunk) Unit {
			return c.parseChunk(ctx, src, cursorKey, chunk, &generations)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (c AntigravityCollector) parseChunk(ctx context.Context, src SourceInfo, cursorKey string, chunk jsonlChunk, gens *map[usageKey][]string) Unit {
	lines, nextCur := chunk.Lines, chunk.Next
	// Path: .../<brain>/<conversation-uuid>/.system_generated/logs/transcript.jsonl
	convID := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(src.Path))))
	sess := api.IngestSession{
		AgentType:         c.Name(),
		ExternalSessionID: convID,
		SourcePath:        src.Path,
		Status:            "active",
	}

	lastModel := chunk.From.LastModel
	for _, ln := range lines {
		var obj map[string]any
		if err := json.Unmarshal(ln.Raw, &obj); err != nil {
			continue
		}

		stepType := strings.ToUpper(strFromMap(obj, "type"))
		ev := api.IngestEvent{
			EventKey:        fmt.Sprintf("off:%d", ln.Offset),
			Sequence:        ln.LineNumber,
			EventType:       "raw",
			Model:           strFromMap(obj, "model"),
			InputTokens:     int64FromAny(obj["input_tokens"]),
			OutputTokens:    int64FromAny(obj["output_tokens"]),
			CacheReadTokens: int64FromAny(obj["cache_read_tokens"]),
			SourceOffset:    ln.Offset,
			OccurredAt:      parseTimeFlexible(obj["created_at"]),
			RawPayload:      ln.Raw,
		}
		if key := (usageKey{ev.InputTokens, ev.OutputTokens, ev.CacheReadTokens}); ev.Model == "" && key != (usageKey{}) {
			if *gens == nil {
				*gens = antigravityModels(ctx, src.Path)
			}
			if q := (*gens)[key]; len(q) > 0 {
				ev.Model, (*gens)[key] = q[0], q[1:]
			} else {
				ev.Model = lastModel
			}
		}
		if ev.Model != "" {
			lastModel = ev.Model
			sess.ModelName = ev.Model
		}

		if toolCalls, ok := obj["tool_calls"].([]any); ok && len(toolCalls) > 0 {
			ev.EventType = "tool_use"
			ev.ToolCalls = len(toolCalls)
			ev.Role = "assistant"
			var names []string
			for _, tc := range toolCalls {
				switch v := tc.(type) {
				case string:
					names = append(names, v)
				case map[string]any:
					if n := strFromMap(v, "name"); n != "" {
						names = append(names, n)
					}
				}
			}
			if len(names) > 0 {
				ev.ToolName = names[0]
			}
		}

		if ev.EventType == "raw" {
			switch stepType {
			case "USER_INPUT":
				ev.EventType = "user_message"
				ev.Role = "user"
			case "PLANNER_RESPONSE":
				ev.EventType = "assistant_message"
				ev.Role = "assistant"
			case "TOOL_OUTPUT", "COMMAND_OUTPUT":
				ev.EventType = "tool_result"
				ev.Role = "tool"
			default:
				ev.EventType = "system"
			}
		}

		ev.ContentPreview = truncate(extractTextContent(obj["content"]), 1000)
		if ev.ContentPreview == "" && ev.ToolName != "" {
			ev.ContentPreview = fmt.Sprintf("Called tool %s", ev.ToolName)
		}

		if ev.EventType == "user_message" && sess.Title == "" && ev.ContentPreview != "" {
			sess.Title = truncate(ev.ContentPreview, 120)
		}

		stretchTimes(&sess, ev.OccurredAt)

		sess.Events = append(sess.Events, ev)
	}

	nextCur.LastModel = lastModel
	fallbackTimes(&sess, src.ModTime)
	return Unit{Session: &sess, CursorKey: cursorKey, Cursor: nextCur}
}
