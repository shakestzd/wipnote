package hooks

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTaskGuardAfterArchive(t *testing.T) {
	dir := taskClaimProject(t, "caller", false)
	path := filepath.Join(dir, ".wipnote", "sessions", fmt.Sprintf("%x.current", sha256.Sum256([]byte("caller"))))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("archived"), 0600); err != nil {
		t.Fatal(err)
	}
	if checkYoloWorkItemGuard("Edit", "", false, "caller", filepath.Join(dir, "main.go"), dir) == "" {
		t.Fatal("allowed edit without claim")
	}
}

func TestTaskSwitchHandoff(t *testing.T) {
	const a, b = "feat-first", "feat-second"
	dir := claimProject(t, a, b)
	for i, id := range []string{a, b, a} {
		holdRoot(t, dir, "old", id, time.Duration(3-i)*time.Hour)
	}
	writeUsageHandoff(dir, "old", 300_000)
	got := startupFrom(t, dir, "new", "old")
	wantHeld(t, dir, "new", a)
	if !strings.Contains(got, "# Resume: "+a) {
		t.Error(got)
	}
}
