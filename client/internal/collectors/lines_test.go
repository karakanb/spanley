package collectors

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTraceLineBoundIncludesUnterminatedInput(t *testing.T) {
	line := strings.Repeat("x", 31) + "\n"
	reader := bufio.NewReaderSize(strings.NewReader(line+strings.Repeat("y", 80)), 16)
	first, err := readTraceLine(reader, 32)
	if err != nil || string(first) != line {
		t.Fatal("could not read valid multi-buffer line")
	}
	if _, err = readTraceLine(reader, 32); err == nil {
		t.Fatal("unterminated line exceeded the limit")
	}
	if string(first) != line {
		t.Fatal("previous line aliases the read buffer")
	}
}

func TestDiscoverySkipsSymlinkedCodexTrace(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".codex", "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "private")
	if err := os.WriteFile(target, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "trace.jsonl")); err != nil {
		t.Skip(err)
	}
	sources, err := (CodexCollector{}).Discover(Options{HomeDir: home})
	if err != nil || len(sources) != 0 {
		t.Fatalf("sources: %v, %v", sources, err)
	}
}
