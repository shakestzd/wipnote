package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

// TestPlanBlocks_JSON confirms the --json form emits a parseable catalog with
// types and required fields.
func TestPlanBlocks_JSON(t *testing.T) {
	var buf bytes.Buffer
	if err := runPlanBlocks(&buf, true); err != nil {
		t.Fatalf("runPlanBlocks(json) failed: %v", err)
	}

	var entries []blockCatalogEntry
	if err := json.Unmarshal(buf.Bytes(), &entries); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, buf.String())
	}
	if len(entries) != 5 {
		t.Fatalf("expected 5 catalog entries, got %d", len(entries))
	}

	byType := map[string]blockCatalogEntry{}
	for _, e := range entries {
		byType[e.Type] = e
	}
	dm, ok := byType["data-model"]
	if !ok {
		t.Fatal("data-model entry missing")
	}
	if !dm.RequiresRows {
		t.Error("data-model should require rows")
	}
	if len(dm.RequiredFields) == 0 || dm.RequiredFields[0] != "name" {
		t.Errorf("data-model required fields = %v, want [name]", dm.RequiredFields)
	}
	ft, ok := byType["file-tree"]
	if !ok || !ft.RequiresEntries {
		t.Errorf("file-tree should require entries: %+v", ft)
	}
}
