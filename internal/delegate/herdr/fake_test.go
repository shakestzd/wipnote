package herdr

import (
	"encoding/json"
	"testing"
)

// schemaRequired lists, per reply type, the required fields of herdr's API
// schema (protocol 22) for the objects the client reads.
var schemaRequired = map[string][]string{
	"agent":        {"terminal_id", "agent_status", "workspace_id", "tab_id", "pane_id", "focused", "revision"},
	"pane":         {"pane_id", "terminal_id", "workspace_id", "tab_id", "focused", "agent_status", "revision"},
	"tab":          {"tab_id", "workspace_id", "number", "label", "focused", "pane_count", "agent_status"},
	"process_info": {"pane_id"},
	"read":         {"pane_id", "workspace_id", "tab_id", "source", "format", "text", "revision", "truncated"},
	"layout":       {"workspace_id", "tab_id", "zoomed", "area", "focused_pane_id", "panes", "splits"},
}

// missingRequired walks a reply result and names every object field the
// schema requires but the reply lacks.
func missingRequired(result map[string]any) []string {
	var missing []string
	check := func(kind string, obj any) {
		m, _ := obj.(map[string]any)
		for _, f := range schemaRequired[kind] {
			if _, ok := m[f]; !ok {
				missing = append(missing, kind+"."+f)
			}
		}
	}
	for key, v := range result {
		switch key {
		case "agent", "pane", "tab", "process_info", "read", "layout":
			check(key, v)
		case "root_pane":
			check("pane", v)
		case "agents":
			list, _ := v.([]any)
			for _, a := range list {
				check("agent", a)
			}
		}
	}
	return missing
}

func TestFake_RepliesMatchSchema(t *testing.T) {
	args := map[string]any{"agents": []any{map[string]any{"name": "a"}}, "panes": []any{map[string]any{"pane_id": "w1:p2"}}}
	for name := range fakeShapes {
		result, err := buildShape(name, args)
		must(t, err)
		m, _ := result.(map[string]any)
		if m["type"] == nil {
			t.Errorf("shape %s has no type", name)
		}
		if missing := missingRequired(m); len(missing) > 0 {
			t.Errorf("shape %s lacks %v", name, missing)
		}
		// every shape survives a JSON round trip, as the client reads it
		if _, err := json.Marshal(m); err != nil {
			t.Errorf("shape %s: %v", name, err)
		}
	}
	// the checker itself catches a reply that drops a required field
	broken, _ := buildShape("agent_info", nil)
	delete(broken.(map[string]any)["agent"].(map[string]any), "terminal_id")
	if missing := missingRequired(broken.(map[string]any)); len(missing) != 1 || missing[0] != "agent.terminal_id" {
		t.Fatalf("checker missed a dropped field: %v", missing)
	}
	if _, err := buildShape("no_such_shape", nil); err == nil {
		t.Fatal("an unknown shape must be an error")
	}
}
