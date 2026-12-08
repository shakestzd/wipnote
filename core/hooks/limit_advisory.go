package hooks

// The edit advisory (feat-033fec2e): the main model edits source while the
// weekly limit for its own family runs hot. It never blocks.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	limitAdvisoryEvery = 10 * time.Minute
	limitAdvisoryMark  = ".limit-advisory"
)

// sourceExtensions are the files whose edits count as coding work.
var sourceExtensions = []string{
	".go", ".py", ".ipynb", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".svelte", ".vue",
	".rs", ".rb", ".java", ".kt", ".scala", ".swift", ".c", ".h", ".cc", ".cpp", ".hpp", ".cs",
	".php", ".lua", ".sh", ".sql", ".css", ".scss", ".html", ".templ", ".ex", ".exs", ".zig",
}

// guardLimitAdvisory notes the advisory on st. Subagents are skipped: their
// model is not the recorded session model.
func guardLimitAdvisory(st *preToolState) *guardOutcome {
	switch st.event.ToolName {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
	default:
		return nil
	}
	if st.ctx.IsSubagent || limitsSuppressed() || !isSourceEdit(st.event.ToolInput) {
		return nil
	}
	model := SessionModel(st.ctx.ProjectDir, st.ctx.SessionID)
	if model == "" || Limits.Now == nil {
		return nil
	}
	dir := filepath.Join(st.ctx.ProjectDir, ".wipnote", "sessions", st.ctx.SessionID)
	now := Limits.Now()
	last, fresh := lastAdvisory(dir, now)
	if fresh {
		return nil
	}
	hot := hotLimits(st.ctx.ProjectDir)
	for _, l := range hot {
		if l.Kind != "weekly_scoped" || l.Scope == "" || !strings.Contains(strings.ToLower(model), strings.ToLower(l.Scope)) {
			continue
		}
		if claimAdvisory(dir, last, now) {
			st.limitAdvisory = fmt.Sprintf("Limit advisory: %s is at %s and this session runs %s. Delegate this edit %s.",
				l.name(), l.percent(), model, editRoute(accountHot(hot)))
		}
		return nil
	}
	return nil
}

func editRoute(account bool) string {
	if account {
		return "to " + offClaude
	}
	return "with `wipnote delegate spawn --profile standard` or `--harness codex`"
}

func advisoryMark(dir string, n int) string {
	return filepath.Join(dir, limitAdvisoryMark+"."+strconv.Itoa(n))
}

// lastAdvisory is the number of the newest advisory mark, 0 when none, and
// whether it still throttles at now.
func lastAdvisory(dir string, now time.Time) (last int, fresh bool) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		suffix, ok := strings.CutPrefix(e.Name(), limitAdvisoryMark+".")
		if n, err := strconv.Atoi(suffix); ok && err == nil && n > last {
			last = n
		}
	}
	info, err := os.Stat(advisoryMark(dir, last))
	return last, err == nil && now.Sub(info.ModTime()) < limitAdvisoryEvery
}

// claimAdvisory creates the mark after last. Concurrent edits saw the same
// last, so only one creates it. An unwritable mark gives no advisory.
func claimAdvisory(dir string, last int, now time.Time) bool {
	mark := advisoryMark(dir, last+1)
	f, err := os.OpenFile(mark, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return false
	}
	_ = f.Close()
	if os.Chtimes(mark, now, now) != nil {
		return false
	}
	_ = os.Remove(advisoryMark(dir, last))
	return true
}

func isSourceEdit(input map[string]any) bool {
	path := extractFilePath(input)
	if path == "" {
		path, _ = input["notebook_path"].(string)
	}
	return slices.Contains(sourceExtensions, strings.ToLower(filepath.Ext(path)))
}
