package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstallScriptPOSIXShell validates install.sh is valid POSIX sh.
func TestInstallScriptPOSIXShell(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "install.sh")

	// Run `sh -n install.sh` to check syntax without executing
	cmd := exec.Command("sh", "-n", scriptPath)
	if err := cmd.Run(); err != nil {
		t.Fatalf("install.sh failed POSIX sh syntax check: %v", err)
	}
}

// TestInstallScriptTagFormat validates install.sh uses v${VERSION} tag format.
func TestInstallScriptTagFormat(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "install.sh")

	content, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("Failed to read install.sh: %v", err)
	}

	contentStr := string(content)

	// Should use v${VERSION} format, not go/v${VERSION}
	if strings.Contains(contentStr, "go/v") {
		t.Errorf("install.sh contains 'go/v' tag prefix, should use 'v' prefix only")
	}

	// Check that it references GitHub releases with v prefix
	if !strings.Contains(contentStr, "releases/download/v") {
		t.Errorf("install.sh should use 'releases/download/v' for GitHub releases")
	}
}

// TestInstallScriptArchiveFormat validates archive naming matches goreleaser output.
func TestInstallScriptArchiveFormat(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "install.sh")

	content, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("Failed to read install.sh: %v", err)
	}

	contentStr := string(content)

	// Should use underscore-separated format: wipnote_${VERSION}_${OS}_${ARCH}.tar.gz
	// NOT dash-separated: wipnote-${OS}-${ARCH}.tar.gz
	if !strings.Contains(contentStr, "wipnote_") {
		t.Errorf("install.sh should use underscore-separated archive name (wipnote_VERSION_OS_ARCH.tar.gz)")
	}

	// Make sure it doesn't have the old dash format from bootstrap.sh
	if strings.Contains(contentStr, "wipnote-${") || strings.Contains(contentStr, "wipnote-${PLATFORM") {
		t.Errorf("install.sh should not use dash-separated archive name (wipnote-OS-ARCH.tar.gz)")
	}
}
