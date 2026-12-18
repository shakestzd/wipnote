package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/paths"
)

// transcriptOwner is the folder whose store holds the session of a transcript,
// or "" when that cannot be told. The folder the session started in decides.
// projectDir is the current project's store owner. It stands in when the
// session's folder is gone, such as a removed worktree, or was never recorded.
func transcriptOwner(path, projectDir string) string {
	root := filepath.Clean(paths.CodeRoot(projectDir))
	cwd := transcriptCwd(path)
	if cwd == "" {
		// Claude's folder names lose detail, so only the project's own counts.
		if filepath.Base(filepath.Dir(path)) == claudeProjectDirName(root) {
			return projectDir
		}
		return ""
	}
	if owner := paths.StoreOwnerFor(cwd); owner != "" {
		return owner
	}
	if _, err := os.Stat(cwd); os.IsNotExist(err) && withinRoot(cwd, root) {
		return projectDir
	}
	return ""
}

// transcriptCwd is the folder a session started in, or "" when the transcript
// records none.
func transcriptCwd(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, claudeTranscriptScanLimit))
	for {
		var line struct {
			Cwd string `json:"cwd"`
		}
		if err := dec.Decode(&line); err != nil {
			return ""
		}
		if line.Cwd != "" {
			return line.Cwd
		}
	}
}
