package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/usage"
)

const resumeSizeTestSession = "0b7c3f7e-1d2a-4c5b-9e8f-112233445566"

// writeSparseTranscript makes a transcript of exactly size bytes where Claude
// Code would look for it. Truncate makes a sparse file, so the test writes no
// real data.
func writeSparseTranscript(t *testing.T, projectsDir, dir, sessionID string, size int64) {
	t.Helper()
	folder := filepath.Join(projectsDir, usage.ProjectFolderName(dir))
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

// Claude Code names a session's folder from the directory it really runs in,
// so a launch folder reached through a symlink must still find the transcript
// kept under the resolved path's folder.
func TestLargeResumeWarning_SymlinkedDirFindsResolvedFolder(t *testing.T) {
	projects := t.TempDir()
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}
	writeSparseTranscript(t, projects, resolved, resumeSizeTestSession, 150<<20)

	var w bytes.Buffer
	warnLargeResume(&w, projects, link, resumeSizeTestSession)
	if !strings.Contains(w.String(), "150.00 MiB") {
		t.Fatalf("a symlinked launch folder should still warn, got %q", w.String())
	}
}

// With no project root the child runs in the current directory, so an empty
// dir means the working directory.
func TestLargeResumeWarning_EmptyDirUsesWorkingDir(t *testing.T) {
	projects := t.TempDir()
	t.Chdir(t.TempDir())
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	writeSparseTranscript(t, projects, wd, resumeSizeTestSession, 150<<20)

	var w bytes.Buffer
	warnLargeResume(&w, projects, "", resumeSizeTestSession)
	if !strings.Contains(w.String(), "150.00 MiB") {
		t.Fatalf("an empty launch folder should fall back to the working directory, got %q", w.String())
	}
}

// A resume value that is not a plain file name must never be used as a path:
// it could point the stat at an unrelated large file and warn falsely.
func TestLargeResumeWarning_PathLikeIDSilent(t *testing.T) {
	projects := t.TempDir()
	dir := "/Users/someone/proj"
	// A large file one level up from the session folder, and one in a subfolder.
	if err := os.WriteFile(filepath.Join(projects, "escape.jsonl"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(projects, "escape.jsonl"), 150<<20); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(projects, usage.ProjectFolderName(dir), "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSparseTranscript(t, projects, dir, filepath.Join("sub", "inner"), 150<<20)

	for _, id := range []string{"../escape", "sub/inner", ".."} {
		var w bytes.Buffer
		warnLargeResume(&w, projects, dir, id)
		if w.Len() != 0 {
			t.Errorf("id %q is not a plain file stem and should print nothing, got %q", id, w.String())
		}
	}
}
