package collectors_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/karakanb/spanley/client/internal/api"
	"github.com/karakanb/spanley/client/internal/collectors"
	"github.com/karakanb/spanley/client/internal/config"
	"github.com/karakanb/spanley/client/internal/redact"
)

func appendFile(t *testing.T, p, content string) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}

func tokenSums(sessions []api.IngestSession) (in, out, cr int64) {
	for _, s := range sessions {
		for _, ev := range s.Events {
			in += ev.InputTokens
			out += ev.OutputTokens
			cr += ev.CacheReadTokens
		}
	}
	return
}

// A legacy rollout only reports cumulative totals. However it is split across syncs, the counted tokens
// must equal the final totals, as a single read would count them.
func TestCodexCumulativeTokensCountOnceAcrossIncrementalReads(t *testing.T) {
	var lines []string
	for i := 1; i <= 6; i++ {
		lines = append(lines, fmt.Sprintf(`{"timestamp":"2026-12-14T12:0%d:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d}}}}`, i, 1000*i, 600*i, 100*i))
	}
	for _, split := range []int{1, 2, 5} {
		t.Run(fmt.Sprintf("split-after-%d", split), func(t *testing.T) {
			home := t.TempDir()
			state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
			dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "14")
			mustMkdir(t, dir)
			p := filepath.Join(dir, "rollout-legacy.jsonl")
			mustWrite(t, p, strings.Join(lines[:split], "\n")+"\n")

			var all []api.IngestSession
			first, err := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, first...)
			appendFile(t, p, strings.Join(lines[split:], "\n")+"\n")
			second, err := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, second...)

			in, out, cr := tokenSums(all)
			// Final totals: 6000 input of which 3600 cached, 600 output.
			if in != 2400 || cr != 3600 || out != 600 {
				t.Fatalf("got uncached=%d cacheRead=%d out=%d, want 2400/3600/600", in, cr, out)
			}
		})
	}
}

// Rollouts with token_usage_record rows count those; token_count lines read in a later sync must not add more.
func TestCodexUsageRecordsStayCanonicalAcrossReads(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "14")
	mustMkdir(t, dir)
	p := filepath.Join(dir, "rollout-records.jsonl")
	mustWrite(t, p, `{"type":"token_usage_record","payload":{"model":"gpt-5.5","usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":50}}}`+"\n")
	first, _ := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
	appendFile(t, p, `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":50}}}}`+"\n")
	second, _ := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
	in, out, cr := tokenSums(append(first, second...))
	if in != 600 || cr != 400 || out != 50 {
		t.Fatalf("got uncached=%d cacheRead=%d out=%d, want 600/400/50", in, cr, out)
	}
}

// A file bigger than one chunk is emitted as several units; each unit's cursor covers exactly its lines.
func TestLargeTranscriptStreamsInBoundedChunks(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
	dir := filepath.Join(home, ".claude", "projects", "-big")
	mustMkdir(t, dir)
	p := filepath.Join(dir, "big.jsonl")

	pad := strings.Repeat("x", 64<<10)
	var b strings.Builder
	n := 0
	for b.Len() < collectors.ChunkBytes*2+collectors.ChunkBytes/2 {
		fmt.Fprintf(&b, `{"type":"user","sessionId":"big","timestamp":"2026-12-14T10:00:00Z","message":{"role":"user","content":"%d %s"}}`+"\n", n, pad)
		n++
	}
	mustWrite(t, p, b.String())

	var units []collectors.Unit
	events := 0
	err := (collectors.ClaudeCodeCollector{}).Collect(context.Background(), state, collectors.Options{HomeDir: home}, func(u collectors.Unit) error {
		if u.Session != nil {
			events += len(u.Session.Events)
			if sz := len(u.Session.Events) * len(pad); sz > collectors.ChunkBytes+len(pad)*2 {
				t.Fatalf("unit holds %d bytes, over the chunk budget", sz)
			}
		}
		units = append(units, u)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(units) < 3 || events != n {
		t.Fatalf("got %d units / %d events, want >=3 units and %d events", len(units), events, n)
	}
	last := units[len(units)-1].Cursor
	if info, _ := os.Stat(p); last.ByteOffset != info.Size() {
		t.Fatalf("final cursor at %d, file is %d bytes", last.ByteOffset, info.Size())
	}
	// Collect never writes state itself.
	if state.Count() != 0 {
		t.Fatalf("collector wrote %d cursors to state", state.Count())
	}
}

// An emit error (a failed upload) stops the collector before it reads further.
func TestEmitErrorStopsCollection(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
	dir := filepath.Join(home, ".claude", "projects", "-p")
	mustMkdir(t, dir)
	for i := 0; i < 3; i++ {
		mustWrite(t, filepath.Join(dir, fmt.Sprintf("s%d.jsonl", i)), `{"type":"user","message":{"role":"user","content":"hi"}}`+"\n")
	}
	boom := errors.New("upload failed")
	calls := 0
	err := (collectors.ClaudeCodeCollector{}).Collect(context.Background(), state, collectors.Options{HomeDir: home}, func(collectors.Unit) error {
		calls++
		return boom
	})
	if !errors.Is(err, boom) || calls != 1 {
		t.Fatalf("err=%v calls=%d, want the emit error after one call", err, calls)
	}
}

// Unchanged files are skipped without reading; a file rewritten in place (same size) is read again.
func TestRewrittenTranscriptIsReadAgain(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
	dir := filepath.Join(home, ".claude", "projects", "-p")
	mustMkdir(t, dir)
	p := filepath.Join(dir, "s.jsonl")
	mustWrite(t, p, `{"type":"user","message":{"role":"user","content":"aaaa"}}`+"\n")

	opts := collectors.Options{HomeDir: home}
	if s, _ := collectors.Gather(context.Background(), collectors.ClaudeCodeCollector{}, state, opts); len(s) != 1 {
		t.Fatalf("first read: %d sessions", len(s))
	}
	if s, _ := collectors.Gather(context.Background(), collectors.ClaudeCodeCollector{}, state, opts); len(s) != 0 {
		t.Fatalf("unchanged file re-read: %d sessions", len(s))
	}
	mustWrite(t, p, `{"type":"user","message":{"role":"user","content":"bbbb"}}`+"\n")
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(p, future, future)
	s, _ := collectors.Gather(context.Background(), collectors.ClaudeCodeCollector{}, state, opts)
	if len(s) != 1 || !strings.Contains(s[0].Events[0].ContentPreview, "bbbb") {
		t.Fatalf("rewritten file not re-read: %+v", s)
	}
}

// OpenCode is read in pages; an untouched database is skipped; a message rewritten later is sent again.
func TestOpenCodePagesSkipsUnchangedAndResendsUpdatedMessages(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
	ocDir := filepath.Join(home, ".local", "share", "opencode")
	mustMkdir(t, ocDir)
	dbPath := filepath.Join(ocDir, "opencode.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE session_v2 (id TEXT PRIMARY KEY, directory TEXT, title TEXT, version TEXT, model TEXT);
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, time_updated INTEGER, data TEXT);
		INSERT INTO session_v2 VALUES ('s1', '/w', 'T', '1', '');`); err != nil {
		t.Fatal(err)
	}
	const total = 4500
	tx, _ := db.Begin()
	for i := 0; i < total; i++ {
		typ := "assistant"
		if i == 0 {
			typ = "user"
		}
		_, _ = tx.Exec(`INSERT INTO session_message VALUES (?, 's1', ?, ?, ?, ?, '{"role":"assistant","tokens":{"input":1,"output":1}}')`,
			fmt.Sprintf("m%05d", i), typ, i, 1765710000000+int64(i), 1765710000000+int64(i))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	units := 0
	events := 0
	opts := collectors.Options{HomeDir: home}
	err = (collectors.OpenCodeCollector{}).Collect(context.Background(), state, opts, func(u collectors.Unit) error {
		if u.Session != nil {
			units++
			events += len(u.Session.Events)
		}
		if u.CursorKey != "" {
			state.Set(u.CursorKey, u.Cursor)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if events != total || units < 3 {
		t.Fatalf("got %d events in %d units, want %d in >=3 pages", events, units, total)
	}
	if s, _ := collectors.Gather(context.Background(), collectors.OpenCodeCollector{}, state, opts); len(s) != 0 {
		t.Fatalf("unchanged database was read again: %d sessions", len(s))
	}

	if _, err := db.Exec(`UPDATE session_message SET time_updated = time_updated + 999999, data = '{"role":"assistant","tokens":{"input":50,"output":70}}' WHERE id = 'm00010'`); err != nil {
		t.Fatal(err)
	}
	s, err := collectors.Gather(context.Background(), collectors.OpenCodeCollector{}, state, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(s) != 1 || len(s[0].Events) != 1 || s[0].Events[0].EventKey != "oc:m00010" || s[0].Events[0].OutputTokens != 70 {
		t.Fatalf("updated message not re-sent under its key: %+v", s)
	}
}

// The literal prefilter must never change what gets redacted.
func TestRedactionPrefilterMatchesPlainRegexps(t *testing.T) {
	plain := []*regexp.Regexp{
		regexp.MustCompile(`sk-ant-[a-zA-Z0-9\-_]{16,}`),
		regexp.MustCompile(`sk-(proj-)?[a-zA-Z0-9\-_]{20,}`),
		regexp.MustCompile(`gh[pousr]_[A-Za-z0-9_]{24,}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
		regexp.MustCompile(`xox[baprs]-[A-Za-z0-9\-]{10,}`),
		regexp.MustCompile(`spanley_(dev|enr)_[a-f0-9]{16,}`),
		regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9\-\._~\+/]+=*`),
		regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`),
	}
	samples := []string{
		"nothing to see here",
		"key sk-ant-api03-abcdefghijklmnopqrstuvwx and sk-proj-ABCDEFGHIJKLMNOPQRSTUV",
		"Authorization: Bearer abc.def-123", "BEARER xyz", "bEaReR\ttoken==", "bearer",
		"ghp_abcdefghijklmnopqrstuvwxyz0123 ghs_short",
		"AKIA" + "ABCDEFGHIJKLMNOP xoxb-1234567890-abc",
		"spanley_dev_0123456789abcdef0123",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIE\n-----END RSA PRIVATE KEY-----",
		`{"text":"sk-ant-xxxxxxxxxxxxxxxxxxxx","b":"Bearer q"}`,
	}
	for _, in := range samples {
		want := in
		for _, re := range plain {
			want = re.ReplaceAllString(want, "[REDACTED]")
		}
		if got := redact.String(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCorruptStateIsMovedAsideNotSilentlyReset(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	mustWrite(t, p, `{"cursors": {`)
	st, err := config.LoadState(p)
	if !errors.Is(err, config.ErrCorruptState) || st == nil || st.Count() != 0 {
		t.Fatalf("err=%v st=%v", err, st)
	}
	matches, _ := filepath.Glob(p + ".corrupt-*")
	if len(matches) != 1 {
		t.Fatalf("corrupt file not kept aside: %v", matches)
	}
}

// Cursors saved before token totals were tracked are primed from the already-sent part of the rollout.
func TestCodexLegacyCursorIsPrimedFromSentLines(t *testing.T) {
	home := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "state.json")
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "14")
	mustMkdir(t, dir)
	p := filepath.Join(dir, "rollout-old.jsonl")
	sent := `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":5000,"cached_input_tokens":3000,"output_tokens":400}}}}` + "\n"
	mustWrite(t, p, sent)
	// What an older client saved: an offset, no totals.
	mustWrite(t, statePath, fmt.Sprintf(`{"cursors":{"codex:%s":{"byte_offset":%d,"line_number":1,"mod_time_unix":1}}}`, p, len(sent)))
	state, err := config.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	appendFile(t, p, `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":6000,"cached_input_tokens":3500,"output_tokens":450}}}}`+"\n")
	s, err := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	in, out, cr := tokenSums(s)
	if in != 500 || cr != 500 || out != 50 {
		t.Fatalf("got uncached=%d cacheRead=%d out=%d, want only the new delta 500/500/50", in, cr, out)
	}
}

func TestLimitPerFileResumesAcrossPasses(t *testing.T) {
	home := t.TempDir()
	state, _ := config.LoadState(filepath.Join(home, "state.json"))
	path := filepath.Join(home, ".claude", "projects", "repo", "session.jsonl")
	writeFile(t, path, strings.Repeat(`{"type":"user","message":{"content":"hello"}}`+"\n", 5))
	for i, want := range []int{2, 2, 1, 0} {
		s, err := collectors.Gather(context.Background(), collectors.ClaudeCodeCollector{}, state, collectors.Options{HomeDir: home, MaxEventsFile: 2})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, sess := range s {
			n += len(sess.Events)
		}
		if n != want {
			t.Errorf("pass %d got %d events, want %d", i, n, want)
		}
	}
}

func TestOpenCodeEventLimitIsSharedAcrossSchemas(t *testing.T) {
	home := t.TempDir()
	opts := collectors.Options{HomeDir: home, MaxEventsFile: 2}
	state, _ := config.LoadState(filepath.Join(home, "state.json"))
	dir := filepath.Join(home, ".local", "share", "opencode")
	mustMkdir(t, dir)
	db, err := sql.Open("sqlite", filepath.Join(dir, "opencode.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
  create table session (id text primary key,directory text,title text,version text);
  create table message (id text primary key, session_id text,time_created integer,time_updated integer,data text);
  create table session_v2 (id text primary key,directory text,title text,version text,model text);
  create table session_message (id text primary key,session_id text,type text,seq integer,time_created integer,time_updated integer,data text);
  insert into message values ('a','s',1,1,'{}');
  insert into session_message values ('b','s','user',2,2,2,'{}'),('c','s','assistant',3,3,3,'{}');
 `)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	for i, want := range []int{2, 1, 0} {
		s, err := collectors.Gather(context.Background(), collectors.OpenCodeCollector{}, state, opts)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, sess := range s {
			n += len(sess.Events)
		}
		if n != want {
			t.Fatalf("pass %d got %d events, want %d", i, n, want)
		}
	}
}
