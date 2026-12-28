package dockerutils

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The reaper only works in process 1, so CI runs this test binary as process 1 of a container.
func TestReaperRemovesOrphans(t *testing.T) {
	if os.Getpid() != 1 {
		t.Skip("not process 1")
	}

	// The shell ends at once and leaves its child to process 1. The reaper may
	// also collect the shell itself, so the error of Run says nothing.
	_ = exec.CommandContext(t.Context(), "/bin/sh", "-c", "sleep 1 &").Run()

	if orphans := children(t); len(orphans) != 1 {
		t.Fatalf("got the child processes %q, want one", orphans)
	}

	for deadline := time.Now().Add(10 * time.Second); len(children(t)) > 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the child processes %q are still there", children(t))
		}
	}
}

// children returns the status lines of all child processes of process 1, including those that have ended.
func children(t *testing.T) []string {
	t.Helper()

	paths, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil {
		t.Fatal(err)
	}

	var found []string

	for _, path := range paths {
		stat, err := os.ReadFile(path)
		if err != nil {
			continue // ended in the meantime
		}

		// pid (command) state parent ...
		_, fields, _ := bytes.Cut(stat, []byte(") "))
		if bytes.HasPrefix(fields[1:], []byte(" 1 ")) {
			found = append(found, string(stat))
		}
	}

	return found
}
