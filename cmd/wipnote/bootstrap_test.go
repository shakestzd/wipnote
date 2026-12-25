package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// getBootstrapScriptPath returns absolute path to bootstrap.sh from the repo root.
func getBootstrapScriptPath(t *testing.T) string {
	// Get the directory where this test file is located
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("Could not determine current test file location")
	}

	// Walk up from cmd/wipnote/bootstrap_test.go to repo root
	repoRoot := filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))

	scriptPath := filepath.Join(repoRoot, "plugin", "hooks", "bin", "bootstrap.sh")
	return scriptPath
}

// TestBootstrapScriptSyntax verifies the script is valid POSIX sh.
func TestBootstrapScriptSyntax(t *testing.T) {
	scriptPath := getBootstrapScriptPath(t)

	content, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("Failed to read bootstrap.sh: %v", err)
	}

	scriptContent := string(content)

	// Verify it starts with POSIX sh shebang
	if !strings.HasPrefix(scriptContent, "#!/bin/sh") {
		t.Error("bootstrap.sh must start with #!/bin/sh (POSIX sh only)")
	}

	// Verify no bash-specific constructs (note: [[:space:]] is POSIX, not bash)
	bashisms := []string{
		"#!/bin/bash",
		"${var:",
		"${!",
		"=~",
		"+(",
		"$'",
	}

	for _, bashism := range bashisms {
		if strings.Contains(scriptContent, bashism) {
			t.Errorf("bootstrap.sh contains bash-ism: %s", bashism)
		}
	}
}

// BenchmarkBootstrapLogic measures script parsing time (not execution).
func BenchmarkBootstrapLogic(b *testing.B) {
	t := &testing.T{}
	scriptPath := getBootstrapScriptPath(t)

	scriptContent, err := os.ReadFile(scriptPath)
	if err != nil {
		b.Fatalf("Failed to read bootstrap.sh: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = bytes.Count(scriptContent, []byte("command -v"))
	}
}
