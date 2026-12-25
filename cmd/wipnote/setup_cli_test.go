package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsInPATH(t *testing.T) {
	tmp := t.TempDir()

	// Temporarily prepend tmp to PATH.
	orig := os.Getenv("PATH")
	t.Setenv("PATH", tmp+string(os.PathListSeparator)+orig)

	if !isInPATH(tmp) {
		t.Errorf("expected %q to be in PATH", tmp)
	}
	if isInPATH(filepath.Join(tmp, "nonexistent")) {
		t.Error("nonexistent subdir should not be in PATH")
	}
}

func TestCheckExistingTarget_AlreadySymlinked(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "real-binary")
	target := filepath.Join(tmp, "wipnote")

	// Create a fake source file.
	if err := os.WriteFile(src, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src, target); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	done, err := checkExistingTarget(&buf, target, src, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !done {
		t.Error("expected done=true when already symlinked to same source")
	}
	if !strings.Contains(buf.String(), "already set up") {
		t.Errorf("expected 'already set up' in output, got: %s", buf.String())
	}
}

func TestCheckExistingTarget_DifferentFile_NoForce(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "wipnote")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	_, err := checkExistingTarget(&buf, target, "/new/src", false)
	if err == nil {
		t.Error("expected error when target exists and --force not set")
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("expected --force hint in error, got: %v", err)
	}
}

func TestCheckExistingTarget_DifferentFile_Force(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "wipnote")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	done, err := checkExistingTarget(&buf, target, "/new/src", true)
	if err != nil {
		t.Fatalf("unexpected error with --force: %v", err)
	}
	if done {
		t.Error("expected done=false after forced removal")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Error("expected old target to be removed by --force")
	}
}

func TestCreateLink_Symlink(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "real-binary")
	target := filepath.Join(tmp, "link")

	if err := os.WriteFile(src, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := createLink(src, target); err != nil {
		t.Fatalf("createLink failed: %v", err)
	}

	// Verify it's a symlink pointing to src.
	dest, err := os.Readlink(target)
	if err != nil {
		t.Fatalf("expected symlink, got error: %v", err)
	}
	if dest != src {
		t.Errorf("symlink points to %q, want %q", dest, src)
	}
}
