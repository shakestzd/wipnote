package pluginbuild

import (
	"strings"
	"testing"
)

// These tests cover the Gemini-CLI-derived translation helpers retained in
// gemini_compat.go for the Antigravity adapter after the Gemini harness target
// was retired (feat-02f25a24). The gemini adapter itself and its emitter tests
// were removed with the target.

func TestToGeminiCommandTOMLPreservesBackslashes(t *testing.T) {
	// Backslashes, \n sequences, \uXXXX escapes and line-continuation backslashes
	// must all pass through byte-for-byte — the TOML literal string must NOT
	// interpret them.
	body := "run cmd \\\ncontinued\n\\n literal newline escape\n\\ue0b6 unicode escape"
	got, err := toGeminiCommandTOML(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(got, body) {
		t.Errorf("body not preserved byte-for-byte:\nwant body=%q\ngot toml=%q", body, got)
	}
}

func TestToGeminiCommandTOMLRejectsTripleTick(t *testing.T) {
	// A literal ''' in the body cannot appear inside a TOML multiline literal
	// string — the helper must return an error rather than emit unparseable TOML.
	body := "before\n'''\nafter"
	_, err := toGeminiCommandTOML(body)
	if err == nil {
		t.Error("expected error when body contains ''', got nil")
	}
}
