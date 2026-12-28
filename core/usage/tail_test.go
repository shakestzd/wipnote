package usage

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// One chunk can name many folders, and each question about one runs git.
func TestLastFolder_StopsAskingAtTheDeadline(t *testing.T) {
	old := folderBudget
	t.Cleanup(func() { folderBudget = old })
	folderBudget.Deadline = 50 * time.Millisecond
	path := filepath.Join(t.TempDir(), "s.jsonl")
	var lines []string
	for i := range 20 {
		lines = append(lines, fmt.Sprintf(`{"type":"user","cwd":"/p/%d"}`, i))
	}
	writeLines(t, path, lines...)
	asked := 0
	got := LastFolder(path, func(string) bool {
		asked++
		time.Sleep(60 * time.Millisecond) // one question uses up the budget
		return false
	})
	if got != "" || asked != 1 {
		t.Errorf("folder = %q after %d questions, want none after 1", got, asked)
	}
}
