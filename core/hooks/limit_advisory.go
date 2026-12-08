package hooks

// The edit advisory (feat-033fec2e): the main model edits source while the
// weekly limit for its own family runs hot. It never blocks.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	mark := filepath.Join(st.ctx.ProjectDir, ".wipnote", "sessions", st.ctx.SessionID, limitAdvisoryMark)
	now := Limits.Now()
	if info, err := os.Stat(mark); err == nil && now.Sub(info.ModTime()) < limitAdvisoryEvery {
		return nil
	}
	for _, l := range hotLimits(st.ctx.ProjectDir) {
		if l.Kind != "weekly_scoped" || l.Scope == "" || !strings.Contains(strings.ToLower(model), strings.ToLower(l.Scope)) {
			continue
		}
		// An unwritable mark gives no advisory: it would repeat on every edit.
		if err := os.WriteFile(mark, nil, 0o644); err != nil || os.Chtimes(mark, now, now) != nil {
			return nil
		}
		st.limitAdvisory = fmt.Sprintf("Limit advisory: %s is at %s and this session runs %s. "+
			"Delegate this edit with `wipnote delegate spawn --profile standard` or `--harness codex`.",
			l.name(), l.percent(), model)
		return nil
	}
	return nil
}

func isSourceEdit(input map[string]any) bool {
	path := extractFilePath(input)
	if path == "" {
		path, _ = input["notebook_path"].(string)
	}
	return slices.Contains(sourceExtensions, strings.ToLower(filepath.Ext(path)))
}
