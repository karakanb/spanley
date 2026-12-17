package collectors

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/config"
	"github.com/karakanb/spanley/client/internal/redact"
)

func All() []Collector {
	return []Collector{
		ClaudeCodeCollector{},
		ClaudeCoworkCollector{},
		AntigravityCollector{},
		CodexCollector{},
		OpenCodeCollector{},
	}
}

func DiscoverAll(enabled []string, opts Options) map[string][]SourceInfo {
	out := make(map[string][]SourceInfo)
	for _, col := range All() {
		if len(enabled) > 0 && !slices.Contains(enabled, col.Name()) {
			continue
		}
		sources, err := col.Discover(opts)
		if err != nil {
			continue
		}
		out[col.Name()] = sources
	}
	return out
}

// Stream runs the enabled collectors in order, redacting each unit (when asked) before handing it to emit.
// A collector that fails is reported through onErr and the rest still run; an emit error stops everything.
func Stream(ctx context.Context, state *config.State, enabled []string, opts Options, emit Emit, onErr func(agent string, err error)) error {
	wrapped := emit
	if opts.RedactSecrets {
		wrapped = func(u Unit) error {
			redactUnit(&u)
			return emit(u)
		}
	}
	for _, col := range All() {
		if len(enabled) > 0 && !slices.Contains(enabled, col.Name()) {
			continue
		}
		var emitErr error
		err := col.Collect(ctx, state, opts, func(u Unit) error {
			if err := wrapped(u); err != nil {
				emitErr = err
				return err
			}
			return nil
		})
		if emitErr != nil {
			return emitErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil && onErr != nil {
			onErr(col.Name(), err)
		}
	}
	return nil
}

// Mask identifiers without collapsing unrelated sessions or event keys.
func safeID(id string) string {
	if redact.String(id) == id {
		return id
	}
	return fmt.Sprintf("masked-%x", sha256.Sum256([]byte(id)))
}

func redactUnit(u *Unit) {
	s := u.Session
	if s == nil {
		return
	}
	s.ExternalSessionID = safeID(s.ExternalSessionID)
	for _, field := range []*string{&s.Title, &s.SourcePath, &s.WorkingDirectory, &s.ProjectName, &s.GitRepo, &s.GitBranch, &s.ModelName, &s.AgentVersion, &s.Status} {
		*field = redact.String(*field)
	}
	if s.Metadata != nil {
		raw, err := json.Marshal(s.Metadata)
		s.Metadata = nil
		if err == nil {
			var clean map[string]any
			if json.Unmarshal(redactJSON(raw), &clean) == nil {
				s.Metadata = clean
			}
		}
	}
	for j := range s.Events {
		ev := &s.Events[j]
		ev.EventKey = safeID(ev.EventKey)
		for _, field := range []*string{&ev.ContentPreview, &ev.ToolName, &ev.Role, &ev.Model, &ev.EventType} {
			*field = redact.String(*field)
		}
		ev.RawPayload = redactJSON(ev.RawPayload)
	}
}

// Inspect decoded strings so JSON escapes cannot hide tokens. Preserve all
// other bytes, including the exact numeric representation and field order.
func redactJSON(raw []byte) json.RawMessage {
	if !json.Valid(raw) {
		return json.RawMessage(`{"redacted":true}`)
	}
	var out []byte
	start := 0
	for i := 0; i < len(raw); i++ {
		if raw[i] != '"' {
			continue
		}
		from := i
		escaped := false
		for i++; raw[i] != '"'; i++ {
			if raw[i] == '\\' {
				escaped = true
				i++
			}
		}
		value := raw[from+1 : i]
		if escaped {
			var decoded string
			if err := json.Unmarshal(raw[from:i+1], &decoded); err != nil {
				return json.RawMessage(`{"redacted":true}`)
			}
			value = []byte(decoded)
		}
		if masked, changed := redact.BytesChanged(value); changed {
			out = append(out, raw[start:from]...)
			encoded, _ := json.Marshal(string(masked))
			out = append(out, encoded...)
			start = i + 1
		}
	}
	if start == 0 {
		return raw
	}
	return append(out, raw[start:]...)
}

// CollectAll gathers everything new from the enabled collectors into memory, committing cursors as it goes
// (unless opts.DryRun). The daemon streams instead; this is for tests and small reads.
func CollectAll(ctx context.Context, state *config.State, enabled []string, opts Options) ([]api.IngestSession, error) {
	var collected []api.IngestSession
	for _, col := range All() {
		if len(enabled) > 0 && !slices.Contains(enabled, col.Name()) {
			continue
		}
		sessions, err := Gather(ctx, col, state, opts)
		if err != nil {
			return collected, err
		}
		if opts.RedactSecrets {
			for i := range sessions {
				u := Unit{Session: &sessions[i]}
				redactUnit(&u)
			}
		}
		collected = append(collected, sessions...)
	}
	return collected, nil
}
