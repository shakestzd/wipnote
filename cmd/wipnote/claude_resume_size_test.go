package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const resumeSizeTestSession = "0b7c3f7e-1d2a-4c5b-9e8f-112233445566"

// writeSparseTranscript makes a transcript of exactly size bytes where Claude
// Code would look for it. Truncate makes a sparse file, so the test writes no
// real data.
func writeSparseTranscript(t *testing.T, projectsDir, dir, sessionID string, size int64) {
	t.Helper()
	folder := filepath.Join(projectsDir, claudeProjectDirName(dir))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, sessionID+".jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
}

func TestLargeResumeWarning_AboveLimitNamesSize(t *testing.T) {
	projects := t.TempDir()
	dir := "/Users/someone/proj"
	// 150 MiB: over the 100 MiB limit the spec names.
	writeSparseTranscript(t, projects, dir, resumeSizeTestSession, 150<<20)

	var w bytes.Buffer
	warnLargeResume(&w, projects, dir, resumeSizeTestSession)
	got := w.String()
	if !strings.HasPrefix(got, "wipnote: ") {
		t.Fatalf("warning should use the launcher's wipnote: style, got %q", got)
	}
	if !strings.Contains(got, "150.00 MiB") {
		t.Fatalf("warning should name the size 150.00 MiB, got %q", got)
	}
	if !strings.Contains(got, "Claude Code") {
		t.Fatalf("warning should say Claude Code does the reading, got %q", got)
	}
	if strings.Count(got, "\n") != 1 {
		t.Fatalf("warning should be exactly one line, got %q", got)
	}
}

func TestLargeResumeWarning_BelowLimitSilent(t *testing.T) {
	projects := t.TempDir()
	dir := "/Users/someone/proj"
	writeSparseTranscript(t, projects, dir, resumeSizeTestSession, 99<<20)

	var w bytes.Buffer
	warnLargeResume(&w, projects, dir, resumeSizeTestSession)
	if w.Len() != 0 {
		t.Fatalf("a transcript under the limit should print nothing, got %q", w.String())
	}
}

func TestLargeResumeWarning_MissingFileSilent(t *testing.T) {
	var w bytes.Buffer
	warnLargeResume(&w, t.TempDir(), "/Users/someone/proj", resumeSizeTestSession)
	if w.Len() != 0 {
		t.Fatalf("a missing transcript should print nothing, got %q", w.String())
	}
}

func TestLargeResumeWarning_NoSessionIDSilent(t *testing.T) {
	projects := t.TempDir()
	dir := "/Users/someone/proj"
	// A file named ".jsonl" must not be found for an empty id.
	writeSparseTranscript(t, projects, dir, "", 150<<20)

	var w bytes.Buffer
	warnLargeResume(&w, projects, dir, "")
	if w.Len() != 0 {
		t.Fatalf("a launch with no resume id should print nothing, got %q", w.String())
	}
}
