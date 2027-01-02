package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/usage"
)

// largeResumeTranscriptBytes is the transcript size above which a resume
// warns. Claude Code reads the whole transcript before it draws anything; a
// 584 MiB file took minutes and looked like a wipnote hang (bug-a504bb09).
// Ordinary long sessions stay well under 100 MiB, so the line stays rare.
const largeResumeTranscriptBytes = 100 << 20

// warnLargeResume prints one line on w when the transcript Claude Code will
// load for sessionID is over largeResumeTranscriptBytes. dir is the directory
// Claude runs in; an empty dir means the current directory, where the child
// then starts. Claude keeps a session's transcript under that directory's
// folder in projectsDir. It only stats the file, never reads it, and prints
// nothing when there is no id, the id is not a plain file name, or no file.
//
// A bare resume (no id) stays silent on purpose: Claude then opens its session
// picker, so the transcript it loads is not known yet, and guessing the newest
// one could warn about a session the person never picks.
func warnLargeResume(w io.Writer, projectsDir, dir, sessionID string) {
	if projectsDir == "" || !plainSessionStem(sessionID) {
		return
	}
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return
		}
		dir = wd
	}
	size, ok := resumeTranscriptSize(projectsDir, dir, sessionID+".jsonl")
	if !ok || size <= largeResumeTranscriptBytes {
		return
	}
	fmt.Fprintf(w, "wipnote: this session's transcript is %s; Claude Code reads all of it before it shows anything, so the start may take minutes\n", humanBytes(size))
}

// plainSessionStem reports whether id can name a transcript file as is. A
// resume value with a path part could point the stat at an unrelated file and
// warn falsely, so only a bare file stem is checked.
func plainSessionStem(id string) bool {
	return id != "" && filepath.Base(id) == id && !strings.Contains(id, "..")
}

// resumeTranscriptSize stats the transcript under dir's folder, then, on a
// miss, under the folder of dir with symlinks resolved: Claude names the folder
// from the directory it really runs in, which a symlinked launch path hides.
func resumeTranscriptSize(projectsDir, dir, name string) (int64, bool) {
	if fi, err := os.Stat(filepath.Join(projectsDir, usage.ProjectFolderName(dir), name)); err == nil {
		return fi.Size(), true
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved == dir {
		return 0, false
	}
	fi, err := os.Stat(filepath.Join(projectsDir, usage.ProjectFolderName(resolved), name))
	if err != nil {
		return 0, false
	}
	return fi.Size(), true
}
