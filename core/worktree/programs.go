package worktree

import (
	"fmt"
	"strings"
	"time"
)

// inUse says which program still works in the folder that setAside renamed to
// aside, or "". One whose working directory or open file is there can write
// after every other check. The rename keeps new programs out, because they know
// only the old path. So a "" here holds until the folder is gone, except for a
// program that finds the new name by itself. A program of another user may not
// be visible.
func inUse(aside string) string {
	// Only the random end of the name is compared: it is plain ASCII, so neither
	// a link in the path nor the locale of the tool that lists paths matters.
	mark := aside[strings.LastIndex(aside, asideMark):]
	program, err := programUsing(mark)
	// A shell that was just closed can need a moment to end.
	for i := 0; i < 2 && err == nil && program != ""; i++ {
		time.Sleep(500 * time.Millisecond)
		program, err = programUsing(mark)
	}
	if err != nil {
		return "cannot tell whether a program still uses it: " + firstLine(err.Error())
	}
	if program != "" {
		return "a program still has it or a file in it open: " + program
	}
	return ""
}

func describeProgram(name, pid string) string { return fmt.Sprintf("%s (pid %s)", name, pid) }
