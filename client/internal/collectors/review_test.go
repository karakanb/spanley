package collectors_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/karakanb/spanley/client/internal/collectors"
	"github.com/karakanb/spanley/client/internal/config"
	"github.com/karakanb/spanley/client/internal/redact"
)

func TestReviewCodexChunkTotals(t *testing.T) {
	home := t.TempDir()
	state, loadErr := config.LoadState(filepath.Join(home, "state.json"))
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	p := filepath.Join(home, ".codex", "sessions", "example.jsonl")
	writeFile(t, p, `{"type":"session_meta","payload":{"id":"example"}}`+"\n")
	for _, n := range []int{100, 200} {
		appendFile(t, p, fmt.Sprintf(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d}}}}`+"\n", n))
	}
	var in int64
	for range 3 {
		sessions, err := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home, MaxEventsFile: 1})
		if err != nil {
			t.Fatal(err)
		}
		if len(sessions) != 1 || len(sessions[0].Events) != 1 {
			t.Fatal("expected one event per pass")
		}
		delta, _, _ := tokenSums(sessions)
		in += delta
	}
	if in != 200 {
		t.Errorf("cumulative input counted %d, want 200", in)
	}
}

func TestReviewClaudeStreaming(t *testing.T) {
	home := t.TempDir()
	state, loadErr := config.LoadState(filepath.Join(home, "state.json"))
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	p := filepath.Join(home, ".claude", "projects", "repo", "example.jsonl")
	writeFile(t, p, "")
	var total int64
	for _, n := range []int{10, 40} {
		appendFile(t, p, fmt.Sprintf(`{"type":"assistant","message":{"id":"reply1","usage":{"output_tokens":%d}}}`+"\n", n))
		sessions, err := collectors.Gather(context.Background(), collectors.ClaudeCodeCollector{}, state, collectors.Options{HomeDir: home})
		if err != nil {
			t.Fatal(err)
		}
		_, out, _ := tokenSums(sessions)
		total += out
	}
	if total != 40 {
		t.Errorf("streamed output counted %d, want 40", total)
	}
}

func BenchmarkReviewRedact(b *testing.B) {
	for _, n := range []int{64, 128, 256, 512, 1024} {
		b.Run(fmt.Sprint(n, "KiB"), func(b *testing.B) {
			data := []byte(strings.Repeat("build the project and run tests. ", n*1024/33))
			b.SetBytes(int64(len(data)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				redact.Bytes(data)
			}
		})
	}
}

// Verify continuity across the default 8 MiB chunk boundary.
func TestReviewDefaultCodexChunks(t *testing.T) {
	home := t.TempDir()
	state, loadErr := config.LoadState(filepath.Join(home, "state.json"))
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	p := filepath.Join(home, ".codex", "sessions", "rollout-example.jsonl")
	line := func(n int) string {
		return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d}}}}`+"\n", n)
	}
	writeFile(t, p, `{"type":"session_meta","payload":{"id":"example"}}`+"\n"+line(100)+strings.Repeat(`{"type":"response_item","payload":{"type":"function_call_output","output":"`+strings.Repeat("z", 64*1024)+`"}}`+"\n", 128)+line(200))
	sessions, err := collectors.Gather(context.Background(), collectors.CodexCollector{}, state, collectors.Options{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	in, _, _ := tokenSums(sessions)
	if in != 200 || len(sessions) != 1 {
		t.Errorf("default chunking got %d sessions and %d input tokens, want 1 and 200", len(sessions), in)
	}
}

func TestReviewMetadataHygiene(t *testing.T) {
	home := t.TempDir()
	state, loadErr := config.LoadState(filepath.Join(home, "state.json"))
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	p := filepath.Join(home, ".codex", "sessions", "rollout-example.jsonl")
	marker := "ghp_" + strings.Repeat("X", 30)
	writeFile(t, p, `{"type":"session_meta","payload":{"id":"example","git":{"repository_url":"https://`+marker+`@example.invalid/local"}}}`+"\n")
	checked := false
	err := collectors.Stream(context.Background(), state, []string{"codex"}, collectors.Options{HomeDir: home, RedactSecrets: true}, func(u collectors.Unit) error {
		if u.Session == nil || len(u.Session.Events) == 0 {
			return nil
		}
		checked = true
		if strings.Contains(u.Session.GitRepo, marker) {
			t.Errorf("synthetic marker left in git_repo, masked in raw=%t", !strings.Contains(string(u.Session.Events[0].RawPayload), marker))
		}
		return nil
	}, func(_ string, err error) { t.Error(err) })
	if err != nil {
		t.Fatal(err)
	}
	if !checked {
		t.Fatal("no session collected")
	}
}
