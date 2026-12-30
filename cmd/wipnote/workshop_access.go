package main

import (
	"fmt"
	"io"
	"os"

	"github.com/shakestzd/wipnote/core/paths"
)

// workshopRootAtLaunch is the workshop folder a launched session may write, made
// when missing: a harness ignores an added folder that does not exist yet. It
// returns "" with a warning when the folder cannot be made, and the session
// starts without it.
func workshopRootAtLaunch(warn io.Writer) string {
	dir := paths.WorkshopDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fmt.Fprintf(warn, "wipnote: warning: this session gets no access to the workshop: %v\n", err)
		return ""
	}
	return dir
}

// withWorkshopRoot adds the workshop to the folders a Codex session may write.
// It never decides the sandbox: a session that wipnote and the user left
// without write access stays that way.
func withWorkshopRoot(roots []string, dir string, choice codexSandboxChoice) []string {
	if dir == "" || (len(roots) == 0 && (!choice.Set || choice.ReadOnly)) {
		return roots
	}
	return append(roots, dir)
}
