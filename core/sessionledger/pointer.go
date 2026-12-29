package sessionledger

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// projectFolder matches the folder that Claude names after the full project
// path. That name holds the home folder and the user name, so the ledger stores
// anyProject in its place. The file name alone identifies the transcript.
var projectFolder = regexp.MustCompile(`/projects/[^/]+/`)

const anyProject = "/projects/*/"

// Transcript returns the path of the session's own transcript, or "" when none
// is found. It searches the disk, so call it for the one session you read.
func (r Record) Transcript() string {
	path := r.TranscriptPath
	if path == "" {
		id := r.HarnessSessionID
		if id == "" {
			id = r.SessionID
		}
		path = DeriveTranscriptPath(r.Harness, id)
	}
	if !strings.Contains(filepath.ToSlash(path), anyProject) {
		return path
	}
	matches, _ := filepath.Glob(path)
	return newestFile(matches)
}

// newestFile picks the file a resumed session went on writing, when the session
// has one in more than one project folder.
func newestFile(paths []string) string {
	var newest string
	var at time.Time
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && (newest == "" || info.ModTime().After(at)) {
			newest, at = p, info.ModTime()
		}
	}
	return newest
}

// DeriveTranscriptPath locates a native transcript when the ledger has no path.
// The Claude path has a * for the project folder; Transcript resolves it.
func DeriveTranscriptPath(harness, id string) string {
	home, err := os.UserHomeDir()
	if err != nil || id == "" || strings.ContainsAny(id, "/\\*?[]") || id == ".." {
		return ""
	}
	switch harness {
	case "claude":
		return filepath.Join(harnessDir("CLAUDE_CONFIG_DIR", home, ".claude"), "projects", "*", id+".jsonl")
	case "antigravity":
		return filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs", "transcript.jsonl")
	case "codex":
		// A resume can reference a rollout created on any earlier date.
		matches, _ := filepath.Glob(filepath.Join(harnessDir("CODEX_HOME", home, ".codex"), "sessions", "????", "??", "??", "rollout-*-"+id+".jsonl"))
		if len(matches) > 0 {
			return matches[0]
		}
	}
	return ""
}

// harnessDir is the folder that env names, or the harness's own one in home.
func harnessDir(env, home, name string) string {
	if dir := strings.TrimSpace(os.Getenv(env)); dir != "" {
		return dir
	}
	return filepath.Join(home, name)
}

// portablePath is the stored form of path: relative to the home folder and with
// no project folder name. A path outside the home folder is not stored.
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
	return projectFolder.ReplaceAllString("~/"+filepath.ToSlash(rel), anyProject)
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
