package pluginbuild

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// bug-ecd1d8db: agy 1.5.19 refused the whole hooks.json when an event that is
// no tool event held matcher groups, so no wipnote hook ran. A tool event
// holds matcher groups, and every other event holds plain command handlers.
func TestLiveManifestAntigravityHooksShape(t *testing.T) {
	m := loadLiveManifest(t)
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := writeAntigravityHooks(m, path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("decode: %v\n%s", err, raw)
	}
	spec, ok := file["wipnote"]
	if !ok {
		t.Fatalf("no \"wipnote\" hook in %s", raw)
	}
	seen := map[string]bool{}
	for event, body := range spec {
		if event == "enabled" {
			continue
		}
		seen[event] = true
		var items []map[string]json.RawMessage
		if err := json.Unmarshal(body, &items); err != nil || len(items) == 0 {
			t.Errorf("%s: want a non-empty array, got %s", event, body)
			continue
		}
		for _, item := range items {
			checkAntigravityHookItem(t, event, item)
		}
	}
	for _, want := range []string{"PreInvocation", "PreToolUse", "PostToolUse", "Stop"} {
		if !seen[want] {
			t.Errorf("the generated file has no %s event", want)
		}
	}
}

func checkAntigravityHookItem(t *testing.T, event string, item map[string]json.RawMessage) {
	t.Helper()
	_, hasMatcher := item["matcher"]
	_, hasHooks := item["hooks"]
	_, hasCommand := item["command"]
	if antigravityToolEvents[event] {
		if !hasMatcher || !hasHooks || hasCommand {
			t.Errorf("%s is a tool event: want a matcher group, got %v", event, keysOf(item))
		}
		return
	}
	if hasMatcher || hasHooks || !hasCommand {
		t.Errorf("%s is no tool event: want a plain command handler, got %v", event, keysOf(item))
	}
	if string(item["type"]) != `"command"` {
		t.Errorf("%s: type = %s, want \"command\"", event, item["type"])
	}
}
