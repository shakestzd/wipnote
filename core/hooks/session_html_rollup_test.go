package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/models"
)

// legacyRollupSection is a usage rollup section as the OTel materializer
// wrote it before bug-75edcb53: after the activity log, holding its own list.
const legacyRollupSection = `    <section data-otel-rollup data-harness="claude_code">
        <header>
            <div class="metadata">
                <span class="badge">$0.0100</span>
            </div>
        </header>
        <ol data-prompt-rollups>
            <li data-prompt-id="prompt-A" data-duration-ms="10" data-cost-usd="0.010000" data-tokens-in="1" data-tokens-out="2" data-api-calls="1" data-tool-calls="1">1 tools · 1 API · $0.0100</li>
        </ol>
    </section>
`

// writeSessionWithRollup creates a session file and puts the rollup section
// either after the activity log (the old layout) or before it.
func writeSessionWithRollup(t *testing.T, projectDir, sessionID string, after bool) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(projectDir, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	CreateSessionHTML(projectDir, &models.Session{
		SessionID: sessionID, AgentAssigned: "claude-code", Status: "active",
		CreatedAt: time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC),
	})
	path := filepath.Join(projectDir, ".wipnote", "sessions", sessionID+".html")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	marker := "    </article>"
	if !after {
		marker = "        <section data-activity-log>"
	}
	content = strings.Replace(content, marker, legacyRollupSection+marker, 1)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// activityLogSection returns the activity log section's markup.
func activityLogSection(t *testing.T, content string) string {
	t.Helper()
	start := strings.Index(content, "<section data-activity-log>")
	if start < 0 {
		t.Fatal("no activity log section")
	}
	end := strings.Index(content[start:], "</section>")
	return content[start : start+end]
}

// TestAppendEventToSessionHTML_RollupAfterActivityLog pins bug-75edcb53: an
// entry appended once a rollup section follows the activity log lands in the
// activity log list, and the rollup section is left byte-for-byte as it was.
func TestAppendEventToSessionHTML_RollupAfterActivityLog(t *testing.T) {
	for _, tc := range []struct {
		name  string
		after bool
	}{{"rollup after log", true}, {"rollup before log", false}} {
		t.Run(tc.name, func(t *testing.T) {
			projectDir := t.TempDir()
			path := writeSessionWithRollup(t, projectDir, "rollup-sess", tc.after)

			AppendEventToSessionHTML(projectDir, "rollup-sess", benchSessionEvent(7))

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			content := string(got)
			if !strings.Contains(activityLogSection(t, content), `data-event-id="evt-bench-7"`) {
				t.Errorf("entry is not inside the activity log:\n%s", content)
			}
			if !strings.Contains(content, legacyRollupSection) {
				t.Errorf("rollup section changed:\n%s", content)
			}
		})
	}
}
