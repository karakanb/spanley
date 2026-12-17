package collectors_test

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/collectors"
	"github.com/karakanb/spanley/client/internal/config"
	"github.com/karakanb/spanley/client/internal/redact"
)

func TestAllFiveCollectorsAndIncrementalResumption(t *testing.T) {
	home := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "state.json")
	state, err := config.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Claude Code fixture
	ccDir := filepath.Join(home, ".claude", "projects", "-Users-dev-myapp")
	mustMkdir(t, ccDir)
	ccFile := filepath.Join(ccDir, "cc-session-1.jsonl")
	mustWrite(t, ccFile, `{"type":"user","sessionId":"cc-session-1","cwd":"/Users/dev/myapp","gitBranch":"main","timestamp":"2026-12-14T10:00:00Z","message":{"role":"user","content":"Check my key sk-ant-api03-abcdefghijklmnopqrstuvwx"}}`+"\n"+
		`{"type":"assistant","sessionId":"cc-session-1","timestamp":"2026-12-14T10:00:05Z","message":{"role":"assistant","model":"claude-sonnet-4-6","usage":{"input_tokens":1200,"output_tokens":300,"cache_read_input_tokens":400},"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}`+"\n")

	// 2. Claude Cowork fixture
	cwDir := filepath.Join(home, "Library", "Application Support", "Claude", "local-agent-mode-sessions", "org1", "usr1")
	mustMkdir(t, filepath.Join(cwDir, "local_cw1"))
	mustWrite(t, filepath.Join(cwDir, "local_cw1.json"), `{"sessionId":"local_cw1","title":"Quarterly audit","cwd":"/Users/dev/docs","model":"claude-sonnet-4-6"}`)
	mustWrite(t, filepath.Join(cwDir, "local_cw1", "audit.jsonl"), `{"type":"user","timestamp":"2026-12-14T11:00:00Z","content":"Summarize the compliance folder"}`+"\n")

	// 3. Antigravity fixture
	agDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "conv-ag-1", ".system_generated", "logs")
	mustMkdir(t, agDir)
	mustWrite(t, filepath.Join(agDir, "transcript.jsonl"), `{"step_index":0,"type":"USER_INPUT","created_at":"2026-12-14T12:00:00Z","content":"Build spanley"}`+"\n"+
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-12-14T12:00:04Z","input_tokens":5000,"output_tokens":800,"cache_read_tokens":2000,"tool_calls":["write_file"]}`+"\n")

	// 4. Codex fixture
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "14")
	mustMkdir(t, codexDir)
	mustWrite(t, filepath.Join(codexDir, "rollout-codex-1.jsonl"), `{"timestamp":"2026-12-14T13:00:00Z","type":"session_meta","payload":{"id":"codex-sess-1","cwd":"/Users/dev/api","cli_version":"0.91.2","git":{"branch":"fix/race"}}}`+"\n"+
		`{"timestamp":"2026-12-14T13:00:05Z","type":"response_item","payload":{"type":"function_call","name":"apply_patch","arguments":"diff..."}}`+"\n")

	// 5. OpenCode SQLite fixture
	ocDir := filepath.Join(home, ".local", "share", "opencode")
	mustMkdir(t, ocDir)
	ocDBPath := filepath.Join(ocDir, "opencode.db")
	sqlDB, err := sql.Open("sqlite", ocDBPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sqlDB.Exec(`
		CREATE TABLE session (id TEXT PRIMARY KEY, directory TEXT, title TEXT, version TEXT);
		CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT, time_created INTEGER, time_updated INTEGER, data TEXT);
		INSERT INTO session VALUES ('oc-1', '/Users/dev/evals', 'Eval harness', '1.4.8');
		INSERT INTO message VALUES ('m1', 'oc-1', 1765710000000, 1765710000000, '{"role":"user","text":"Write eval runner","modelID":"claude-opus-4-6","tokens":{"input":900,"output":250}}');
	`)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()

	opts := collectors.Options{
		HomeDir:       home,
		RedactSecrets: true,
	}

	// First pass: should collect all 5 agents!
	sessions, err := collectors.CollectAll(context.Background(), state, nil, opts)
	if err != nil {
		t.Fatal(err)
	}

	seenAgents := map[string]bool{}
	for _, s := range sessions {
		seenAgents[s.AgentType] = true
		if s.AgentType == "claude_code" {
			// Verify secret redaction stripped sk-ant- key.
			if strings.Contains(s.Events[0].ContentPreview, "sk-ant-") {
				t.Fatalf("expected secret redaction in preview, got %q", s.Events[0].ContentPreview)
			}
			if strings.Contains(string(s.Events[0].RawPayload), "sk-ant-") {
				t.Fatalf("expected secret redaction in raw payload, got %s", string(s.Events[0].RawPayload))
			}
		}
	}

	for _, want := range []string{"claude_code", "claude_cowork", "antigravity", "codex", "opencode"} {
		if !seenAgents[want] {
			t.Errorf("missing expected agent %q in collected sessions (got %v)", want, seenAgents)
		}
	}

	// Second pass with no new writes: must return 0 sessions (incremental offset check!).
	second, err := collectors.CollectAll(context.Background(), state, nil, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 0 {
		t.Fatalf("expected 0 sessions on unchanged second pass, got %d", len(second))
	}

	// Append 1 new line to Claude Code file -> must pick up ONLY the 1 new event!
	f, err := os.OpenFile(ccFile, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"assistant","sessionId":"cc-session-1","timestamp":"2026-12-14T10:01:00Z","message":{"role":"assistant","content":"All tests pass!"}}` + "\n")
	f.Close()

	third, err := collectors.CollectAll(context.Background(), state, nil, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(third) != 1 || len(third[0].Events) != 1 {
		t.Fatalf("expected exactly 1 incremental session with 1 new event, got %+v", third)
	}
	if third[0].Events[0].Sequence != 3 {
		t.Fatalf("expected incremental sequence=3, got %d", third[0].Events[0].Sequence)
	}
}

func TestSecretRedactor(t *testing.T) {
	in := "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.abc.def and AKIAIOSFODNN7EXAMPLE and ghp_abcdefghijklmnopqrstuvwxyz123456"
	out := redact.String(in)
	for _, secret := range []string{"eyJhbGci", "AKIAIOSFODNN7EXAMPLE", "ghp_abcdefgh"} {
		if strings.Contains(out, secret) {
			t.Errorf("secret %q leaked in redacted output: %q", secret, out)
		}
	}
}

func TestCodexTokenDeduplicationAndCacheSeparation(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))

	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "14")
	mustMkdir(t, codexDir)
	mustWrite(t, filepath.Join(codexDir, "rollout-dedup.jsonl"),
		`{"timestamp":"2026-12-14T12:00:00Z","type":"session_meta","payload":{"id":"codex-dedup-1","cwd":"/Users/dev/app"}}`+"\n"+
			`{"timestamp":"2026-12-14T12:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":"<environment_context><cwd>/Users/dev/app</cwd></environment_context>"}}`+"\n"+
			`{"timestamp":"2026-12-14T12:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":"Fix the auth bug"}}`+"\n"+
			`{"timestamp":"2026-12-14T12:00:05Z","type":"token_usage_record","payload":{"model":"gpt-5.3-codex","usage":{"input_tokens":10000,"output_tokens":200,"cached_input_tokens":8000,"cache_write_input_tokens":1500}}}`+"\n"+
			`{"timestamp":"2026-12-14T12:00:06Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":10000,"output_tokens":200,"cached_input_tokens":8000},"total_token_usage":{"input_tokens":10000,"output_tokens":200,"cached_input_tokens":8000}}}}`+"\n"+
			`{"timestamp":"2026-12-14T12:00:07Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":10000,"output_tokens":200,"cached_input_tokens":8000},"total_token_usage":{"input_tokens":10000,"output_tokens":200,"cached_input_tokens":8000}}}}`+"\n")

	sessions, err := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}
	if sessions[0].Title != "Fix the auth bug" {
		t.Fatalf("expected human prompt title, got %q", sessions[0].Title)
	}

	var sumIn, sumOut, sumCR, sumCW int64
	for _, ev := range sessions[0].Events {
		sumIn += ev.InputTokens
		sumOut += ev.OutputTokens
		sumCR += ev.CacheReadTokens
		sumCW += ev.CacheWriteTokens
	}
	if sumIn != 500 || sumOut != 200 || sumCR != 8000 || sumCW != 1500 {
		t.Fatalf("expected uncached=500 out=200 cacheRead=8000 cacheWrite=1500, got in=%d out=%d cr=%d cw=%d",
			sumIn, sumOut, sumCR, sumCW)
	}
}

func TestOpenCodeSkipsEmptyModelSwitchedGhostSessions(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))

	ocDir := filepath.Join(home, ".local", "share", "opencode")
	mustMkdir(t, ocDir)
	sqlDB, err := sql.Open("sqlite", filepath.Join(ocDir, "opencode.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = sqlDB.Exec(`
		CREATE TABLE session_v2 (id TEXT PRIMARY KEY, directory TEXT, title TEXT, version TEXT, model TEXT);
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, time_updated INTEGER, data TEXT);
		INSERT INTO session_v2 VALUES ('ghost-1', '/Users/dev/infra', NULL, '1.4.8', '{"id":"glm-5.3"}');
		INSERT INTO session_message VALUES ('gm1', 'ghost-1', 'model-switched', 1, 1765710000000, 1765710000000, '{"model":{"id":"glm-5.3"}}');
		INSERT INTO session_v2 VALUES ('real-1', '/Users/dev/infra', 'Real task', '1.4.8', '{"id":"claude-sonnet-4-6"}');
		INSERT INTO session_message VALUES ('rm1', 'real-1', 'model-switched', 1, 1765710001000, 1765710001000, '{"model":{"id":"claude-sonnet-4-6"}}');
		INSERT INTO session_message VALUES ('rm2', 'real-1', 'user', 2, 1765710002000, 1765710002000, '{"role":"user","text":"Fix bug"}');
	`)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()

	sessions, err := collectors.Gather(context.Background(), collectors.OpenCodeCollector{}, state, collectors.Options{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].ExternalSessionID != "real-1" {
		t.Fatalf("expected only real-1 session, got %+v", sessions)
	}
	if sessions[0].ModelName != "claude-sonnet-4-6" {
		t.Fatalf("expected parsed model name claude-sonnet-4-6, got %q", sessions[0].ModelName)
	}
}

func TestCodexIncrementalContinuationPreservesSessionID(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))

	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "14")
	mustMkdir(t, codexDir)
	p := filepath.Join(codexDir, "rollout-2026-12-14T16-38-19-01a274c6-9075-7ff0-9ee6-5e29ac4be13b.jsonl")
	mustWrite(t, p,
		`{"timestamp":"2026-12-14T12:00:00Z","type":"session_meta","payload":{"id":"01a274c6-9075-7ff0-9ee6-5e29ac4be13b","cwd":"/Users/dev/app"}}`+"\n"+
			`{"timestamp":"2026-12-14T12:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":"Step 1"}}`+"\n")

	first, err := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
	if err != nil || len(first) != 1 {
		t.Fatalf("first pass failed: err=%v len=%d", err, len(first))
	}

	// Append a new event after session_meta is already past the cursor.
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"timestamp":"2026-12-14T14:30:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":"Step 2"}}` + "\n")
	f.Close()

	second, err := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
	if err != nil || len(second) != 1 {
		t.Fatalf("second pass failed: err=%v len=%d", err, len(second))
	}
	if first[0].ExternalSessionID != second[0].ExternalSessionID {
		t.Fatalf("incremental continuation split session ID: pass1=%q pass2=%q", first[0].ExternalSessionID, second[0].ExternalSessionID)
	}
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, p, content string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeCodeSubagentTranscriptsJoinParentWithoutKeyCollisions(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
	projectDir := filepath.Join(home, ".claude", "projects", "-work-repo")
	line := `{"type":"user","sessionId":"sess-1","cwd":"/work/repo","timestamp":"2026-01-01T00:00:00Z","message":{"role":"user","content":"hi"}}` + "\n"
	big := `{"type":"user","sessionId":"sess-1","timestamp":"2026-01-01T00:00:01Z","message":{"role":"user","content":"` + strings.Repeat("x", 400*1024) + `"}}` + "\n"
	writeFile(t, filepath.Join(projectDir, "sess-1.jsonl"), line+big)
	writeFile(t, filepath.Join(projectDir, "sess-1", "subagents", "agent-abc.jsonl"), line)

	sessions, err := collectors.CollectAll(context.Background(), state, []string{"claude_code"}, collectors.Options{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	var largest int
	for _, s := range sessions {
		if s.ExternalSessionID != "sess-1" {
			t.Fatalf("sub-agent transcript should join the parent session, got %q", s.ExternalSessionID)
		}
		for _, ev := range s.Events {
			if keys[ev.EventKey] {
				t.Fatalf("duplicate event key %q", ev.EventKey)
			}
			keys[ev.EventKey] = true
			largest = max(largest, len(ev.RawPayload))
		}
	}
	if !keys["off:0"] || !keys["agent-abc:off:0"] || len(keys) != 3 {
		t.Fatalf("unexpected event keys: %v", keys)
	}
	if largest < 400*1024 {
		t.Fatalf("large payloads must be stored in full, largest was %d bytes", largest)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCodexSubagentRolloutKeepsItsOwnSessionID(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))

	dir := filepath.Join(home, ".codex", "archived_sessions")
	parent := "01a26a1c-0000-7000-8000-000000000001"
	child := "01a26a1d-0000-7000-8000-000000000002"
	meta := func(id string) string {
		return `{"timestamp":"2026-12-12T12:00:00Z","type":"session_meta","payload":{"id":"` + id + `","cwd":"/Users/dev/app"}}` + "\n"
	}
	msg := `{"timestamp":"2026-12-12T12:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":"hi"}}` + "\n"
	writeFile(t, filepath.Join(dir, "rollout-2026-12-12T14-56-32-"+parent+".jsonl"), meta(parent)+msg)
	writeFile(t, filepath.Join(dir, "rollout-2026-12-12T14-57-54-"+child+".jsonl"), meta(child)+meta(parent)+msg)

	sessions, err := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, s := range sessions {
		ids[s.ExternalSessionID] = true
	}
	if len(sessions) != 2 || !ids[parent] || !ids[child] {
		t.Fatalf("expected separate parent and sub-agent sessions, got %v", ids)
	}
}

func TestOpenCodePrefersMigratedV2CopyOfV1Messages(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))

	ocDir := filepath.Join(home, ".local", "share", "opencode")
	mustMkdir(t, ocDir)
	sqlDB, err := sql.Open("sqlite", filepath.Join(ocDir, "opencode.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = sqlDB.Exec(`
		CREATE TABLE session (id TEXT PRIMARY KEY, directory TEXT, title TEXT, version TEXT);
		CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT, time_created INTEGER, time_updated INTEGER, data TEXT);
		CREATE TABLE session_v2 (id TEXT PRIMARY KEY, directory TEXT, title TEXT, version TEXT, model TEXT);
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, time_updated INTEGER, data TEXT);
		INSERT INTO session VALUES ('s1', '/Users/dev/app', 'Task', '1.0');
		INSERT INTO message VALUES ('m1', 's1', 1765710000000, 1765710000000, '{"role":"user"}');
		INSERT INTO message VALUES ('m2', 's1', 1765710001000, 1765710001000, '{"role":"assistant"}');
		INSERT INTO session_v2 VALUES ('s1', '/Users/dev/app', 'Task', '1.0', '');
		INSERT INTO session_message VALUES ('m1', 's1', 'user', 1, 1765710000000, 1765710000000, '{"role":"user","text":"Fix bug"}');
		INSERT INTO session_message VALUES ('m3', 's1', 'assistant', 3, 1765710002000, 1765710002000, '{"content":[{"type":"tool","name":"read"},{"type":"text","text":"x"},{"type":"tool","name":"edit"}]}');
	`)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()

	sessions, err := collectors.Gather(context.Background(), collectors.OpenCodeCollector{}, state, collectors.Options{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, s := range sessions {
		for _, ev := range s.Events {
			seen[ev.EventKey]++
			if ev.EventKey == "oc:m3" && ev.ToolCalls != 2 {
				t.Fatalf("expected m3 to report 2 tool calls, got %d", ev.ToolCalls)
			}
			if ev.EventKey == "oc:m1" && ev.ContentPreview != "Fix bug" {
				t.Fatalf("expected the v2 copy of m1, got %q", ev.ContentPreview)
			}
		}
	}
	if seen["oc:m1"] != 1 || seen["oc:m2"] != 1 {
		t.Fatalf("expected each message exactly once, got %v", seen)
	}
}

func TestClaudeCodeCountsEachResponsesUsageOnce(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
	path := filepath.Join(home, ".claude", "projects", "-work-repo", "sess-1.jsonl")
	block := func(id string, out int, kind string) string {
		return `{"type":"assistant","sessionId":"sess-1","timestamp":"2026-01-01T00:00:00Z","message":{"id":"` + id +
			`","role":"assistant","model":"claude-opus-5-5","content":[{"type":"` + kind + `"}],"usage":{"input_tokens":2,"output_tokens":` +
			fmt.Sprint(out) + `,"cache_read_input_tokens":1000,"cache_creation_input_tokens":50}}}` + "\n"
	}
	// One response written as three lines (its streamed output count grows), then the start of a second response.
	writeFile(t, path, block("msg_1", 10, "thinking")+block("msg_1", 40, "text")+block("msg_1", 40, "tool_use")+block("msg_2", 7, "text"))

	collect := func() (in, out, cacheRead, cacheWrite int64) {
		sessions, err := collectors.Gather(context.Background(), collectors.ClaudeCodeCollector{}, state, collectors.Options{HomeDir: home})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range sessions {
			for _, ev := range s.Events {
				in += ev.InputTokens
				out += ev.OutputTokens
				cacheRead += ev.CacheReadTokens
				cacheWrite += ev.CacheWriteTokens
			}
		}
		return
	}

	if in, out, cr, cw := collect(); in != 4 || out != 47 || cr != 2000 || cw != 100 {
		t.Fatalf("first sync: got in=%d out=%d cacheRead=%d cacheWrite=%d, want 4/47/2000/100", in, out, cr, cw)
	}

	// The second response's next block arrives in a later sync: it was already counted.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(block("msg_2", 7, "tool_use"))
	f.Close()
	if in, out, cr, cw := collect(); in != 0 || out != 0 || cr != 0 || cw != 0 {
		t.Fatalf("second sync recounted msg_2: in=%d out=%d cacheRead=%d cacheWrite=%d", in, out, cr, cw)
	}
}

// generationRecord encodes an Antigravity gen_metadata blob: {1: {4: {2: input, 3: output, 5: cacheRead}, 19: model}}.
func generationRecord(model string, input, output, cacheRead uint64) []byte {
	field := func(b []byte, num int, payload []byte) []byte {
		b = binary.AppendUvarint(b, uint64(num<<3|2))
		b = binary.AppendUvarint(b, uint64(len(payload)))
		return append(b, payload...)
	}
	varint := func(b []byte, num int, v uint64) []byte {
		return binary.AppendUvarint(binary.AppendUvarint(b, uint64(num<<3)), v)
	}
	usage := varint(varint(varint(varint(nil, 1, 1437), 2, input), 3, output), 5, cacheRead)
	gen := field(field(varint(nil, 3, 1437), 4, usage), 19, []byte(model))
	return field(field(nil, 2, nil), 1, gen)
}

func TestAntigravityTakesEachResponsesModelFromTheConversationDatabase(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
	root := filepath.Join(home, ".gemini", "antigravity-cli")
	transcript := filepath.Join(root, "brain", "conv-1", ".system_generated", "logs", "transcript.jsonl")
	line := func(step int, model string, in, out, cr int) string {
		m := ""
		if model != "" {
			m = `"model":"` + model + `",`
		}
		return fmt.Sprintf(`{"type":"PLANNER_RESPONSE","source":"MODEL","status":"DONE",%s"created_at":"2026-11-16T18:30:%02dZ","step_index":%d,"input_tokens":%d,"output_tokens":%d,"cache_read_tokens":%d}`+"\n", m, step, step, in, out, cr)
	}
	writeFile(t, transcript,
		`{"type":"USER_INPUT","source":"USER","created_at":"2026-11-16T18:30:00Z","step_index":0,"content":"hi"}`+"\n"+
			line(1, "", 9805, 251, 0)+ // the transcript names no model: the database says Gemini 4 Carbon
			line(3, "gemini-4-neon-high", 2701, 209, 9806)+ // the transcript's own model wins
			line(5, "", 640, 80, 12000)+ // a Claude response, named only in the database
			line(7, "", 50, 10, 13000)) // no generation record: the previous response's model carries on

	dbPath := filepath.Join(root, "conversations", "conv-1.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE gen_metadata (idx integer PRIMARY KEY, data blob, size integer NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	for i, rec := range [][]byte{
		generationRecord("gemini-4-carbon", 9805, 251, 0),
		generationRecord("gemini-4-neon", 2701, 209, 9806),
		generationRecord("claude-opus-5-5-high", 640, 80, 12000),
	} {
		if _, err := db.Exec(`INSERT INTO gen_metadata (idx, data) VALUES (?, ?)`, i, rec); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	collect := func() api.IngestSession {
		sessions, err := collectors.Gather(context.Background(), collectors.AntigravityCollector{}, state, collectors.Options{HomeDir: home})
		if err != nil || len(sessions) != 1 {
			t.Fatalf("collect: %v, %d sessions", err, len(sessions))
		}
		return sessions[0]
	}
	sess := collect()
	var got []string
	for _, ev := range sess.Events {
		if ev.InputTokens > 0 {
			got = append(got, ev.Model)
		}
	}
	want := []string{"gemini-4-carbon", "gemini-4-neon-high", "claude-opus-5-5-high", "claude-opus-5-5-high"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("models = %v, want %v", got, want)
	}
	if sess.ModelName != "claude-opus-5-5-high" {
		t.Fatalf("session model = %q", sess.ModelName)
	}

	// A response appended later, with neither a model nor a record, keeps the model in use across syncs.
	f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(line(9, "", 70, 5, 13100))
	f.Close()
	if sess := collect(); len(sess.Events) != 1 || sess.Events[0].Model != "claude-opus-5-5-high" {
		t.Fatalf("later sync: %+v", sess.Events)
	}
}
