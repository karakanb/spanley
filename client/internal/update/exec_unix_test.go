//go:build unix

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func TestRestartRunsNewBinaryInPlace(t *testing.T) {
	if marker := os.Getenv("SPANLEY_RESTART_MARKER"); marker != "" {
		// Helper process: replace ourselves with the script, which records that it ran.
		t.Fatal(Restart(os.Getenv("SPANLEY_RESTART_TARGET")))
	}
	dir := t.TempDir()
	target, marker := filepath.Join(dir, "new"), filepath.Join(dir, "ran")
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho \"$$\" > \"$SPANLEY_RESTART_MARKER\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestartRunsNewBinaryInPlace$")
	cmd.Env = append(os.Environ(), "SPANLEY_RESTART_MARKER="+marker, "SPANLEY_RESTART_TARGET="+target)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helper failed: %v\n%s", err, out)
	}
	pid, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal("new binary did not run")
	}
	if want := []byte(strconv.Itoa(cmd.Process.Pid) + "\n"); string(pid) != string(want) {
		t.Errorf("new binary ran as pid %s, want the original pid %s", pid, want)
	}
}
