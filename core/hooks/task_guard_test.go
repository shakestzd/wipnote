package hooks

import (
	"bytes"
	"strings"
	"testing"
)

func TestTaskCreatedBlocksNativeTask(t *testing.T) {
	result, err := TaskCreated(&CloudEvent{TaskID: "legacy"})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := emitClaudeResponseForEvent(&b, "TaskCreated", result); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"decision":"block"`) || !strings.Contains(b.String(), "wipnote task create") {
		t.Fatalf("expected blocking task guard, got %s", b.String())
	}
}
