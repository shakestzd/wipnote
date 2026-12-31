package hooks

import (
	"os"
	"regexp"
	"strings"
)

var workItemIDInTextPattern = regexp.MustCompile(`\b(?:feat|bug|spk|trk|pln|spc|plan|spec)-[0-9a-f]{8}\b`)

// selfBinary returns the path to the wipnote binary for self-invocation.
//
// Resolution order:
//  1. os.Executable() — the binary currently running (which is whatever
//     resolved on PATH when Claude Code invoked the hook command). This is
//     the canonical answer: if `wipnote hook X` is running, self-invoking
//     `wipnote Y` should use the same binary.
//  2. "wipnote" on PATH (fallback when os.Executable() fails, rare).
//
// Note: previous versions checked `$CLAUDE_PLUGIN_ROOT/hooks/bin/wipnote`
// first. That fallback was removed because (a) hooks.json invokes the PATH
// `wipnote` directly, so the hook process already IS the PATH binary;
// (b) a stale binary lingering under plugin/hooks/bin/ could silently
// shadow the current install. Trust PATH — single source of truth.
func selfBinary() string {
	if exe, err := os.Executable(); err == nil {
		return exe
	}
	return "wipnote"
}

func inferTypeName(id string) string {
	switch {
	case strings.HasPrefix(id, "bug-"):
		return "bug"
	case strings.HasPrefix(id, "spk-"):
		return "spike"
	default:
		return "feature"
	}
}
