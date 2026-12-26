package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// A Claude conversation is a transcript that holds a message.
func TestHasConversation(t *testing.T) {
	data := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", data)
	dir := filepath.Join(data, "projects", "-repo-w1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for sid, body := range map[string]string{
		"said":  `{"type":"user","sessionId":"said","message":{"role":"user","content":"hello"}}` + "\n",
		"empty": "",
		"title": `{"type":"custom-title","customTitle":"x","sessionId":"title"}` + "\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, sid+".jsonl"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for sid, want := range map[string]bool{"said": true, "empty": false, "title": false, "missing": false} {
		if got := hasConversation(session.HarnessClaude, sid); got != want {
			t.Errorf("%s: %v, want %v", sid, got, want)
		}
	}
	if !hasConversation(session.HarnessAntigravity, "missing") {
		t.Error("other harnesses are left to resume")
	}
}
