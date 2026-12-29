package sessionledger

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var claudeProjectSeparator = regexp.MustCompile("[^a-zA-Z0-9-]")

// DeriveTranscriptPath locates a native transcript when the ledger has no path.
func DeriveTranscriptPath(harness, id, projectDir string) string {
	home, err := os.UserHomeDir()
	if err != nil || id == "" || strings.ContainsAny(id, "/\\*?[]") || id == ".." {
		return ""
	}
	switch harness {
	case "claude":
		encoded := claudeProjectSeparator.ReplaceAllString(projectDir, "-")
		return filepath.Join(home, ".claude", "projects", encoded, id+".jsonl")
	case "antigravity":
		return filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs", "transcript.jsonl")
	case "codex":
		// A resume can reference a rollout created on any earlier date.
		matches, _ := filepath.Glob(filepath.Join(home, ".codex", "sessions", "????", "??", "??", "rollout-*-"+id+".jsonl"))
		if len(matches) > 0 {
			return matches[0]
		}
	}
	return ""
}

func portablePath(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(home, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return ""
	}
	return "~/" + filepath.ToSlash(rel)
}

func expandPath(path string) string {
	rel, ok := strings.CutPrefix(path, "~/")
	if !ok || !filepath.IsLocal(rel) {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, rel)
}
