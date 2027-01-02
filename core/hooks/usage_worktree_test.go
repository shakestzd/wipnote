package hooks

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// The hook of a session in a worktree writes the switch into the main store.
// The report on that store then counts the calls of that same session.
func TestSwitchInAWorktreeIsCountedByTheReport(t *testing.T) {
	for name, outside := range map[string]bool{"in the project": false, "outside the project": true} {
		t.Run(name, func(t *testing.T) {
			dir, e := switchEvent(t, "")
			wt := filepath.Join(dir, ".claude", "worktrees", "w")
			if outside {
				wt = filepath.Join(t.TempDir(), "w")
			}
			for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "x"}, {"worktree", "add", "-q", wt}} {
				if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			real, err := filepath.EvalSymlinks(wt)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			folder := filepath.Join(root, regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(real, "-"))
			if err := os.MkdirAll(folder, 0o755); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			call := func(id string, at time.Time) string {
				return fmt.Sprintf(`{"type":"assistant","cwd":%q,"timestamp":%q,"message":{"id":%q,"usage":{"input_tokens":260000}}}`+"\n", real, at.UTC().Format(time.RFC3339Nano), id)
			}
			e.CWD, e.TranscriptPath = real, filepath.Join(folder, e.SessionID+".jsonl")
			lines := call("before", now.Add(-time.Second)) + call("after", now.Add(time.Hour))
			if err := os.WriteFile(e.TranscriptPath, []byte(lines), 0o644); err != nil {
				t.Fatal(err)
			}
			if r := switchPrompt(t, e); r.Decision != "block" {
				t.Fatalf("the hook did not hold the prompt: %+v", r)
			}
			agg, err := usage.Scan(usage.ScanOptions{Root: root})
			if err != nil {
				t.Fatal(err)
			}
			log := usage.ReadFreshLog(filepath.Join(dir, ".wipnote"))
			if _, ok := log.SwitchedAt(); !ok {
				t.Fatal("the main store has no switch")
			}
			if got := agg.FreshStart(log, now.Add(-usage.Window), now.Add(2*time.Hour)).Cost; got.Before.Calls != 1 || got.After.Calls != 1 {
				t.Errorf("before %+v after %+v, want one call on each side", got.Before, got.After)
			}
		})
	}
}
