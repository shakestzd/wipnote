package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// largeResumeTranscriptBytes is the transcript size above which a resume
// warns. Claude Code reads the whole transcript before it draws anything; a
// 584 MiB file took minutes and looked like a wipnote hang (bug-a504bb09).
// Ordinary long sessions stay well under 100 MiB, so the line stays rare.
const largeResumeTranscriptBytes = 100 << 20

// warnLargeResume prints one line on w when the transcript Claude Code will
// load for sessionID is over largeResumeTranscriptBytes. dir is the directory
// Claude runs in; Claude keeps a session's transcript under that directory's
// folder in projectsDir. It only stats the file, never reads it, and prints
// nothing when there is no id or no file.
func warnLargeResume(w io.Writer, projectsDir, dir, sessionID string) {
	if sessionID == "" || projectsDir == "" {
		return
	}
	path := filepath.Join(projectsDir, claudeProjectDirName(dir), sessionID+".jsonl")
	fi, err := os.Stat(path)
	if err != nil || fi.Size() <= largeResumeTranscriptBytes {
		return
	}
	fmt.Fprintf(w, "wipnote: this session's transcript is %s; Claude Code reads all of it before it shows anything, so the start may take minutes\n", humanBytes(fi.Size()))
}
