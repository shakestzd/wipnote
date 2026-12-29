package hooks

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/procid"
)

// Whose hook writes a delegate event. A harness that a
// worker's tool call starts, such as claude -p or codex exec, inherits
// WIPNOTE_DELEGATE_RUN, so its hooks write into the worker's run folder too.
//
// The harness process tells them apart. Claude, Codex and agy each keep one
// process across /clear, /new, /branch, /resume and a compaction, and a
// nested harness is always another one. The run's first event pins the
// worker's process in the run folder: nothing nested can come before it. The run
// id reaches a harness only from delegate boot or from the worker itself.
const (
	delegateOriginWorker = "worker"
	delegateOriginNested = "nested"
	// delegateHarnessFile holds the pinned process ("<pid>@<start>").
	delegateHarnessFile = "harness.proc"
	// delegateHarnessNext stands there from boot to the harness's first hook.
	delegateHarnessNext = "boot"
)

// delegateOrigin says who runs this hook: the worker, a nested harness, or ""
// when there is no proof. A wrong "nested" would silence the worker, so it
// needs proof: another process while the worker's own still runs. That
// process then stays nested when the worker is gone. The session id proves
// nothing: a nested harness can continue the worker's (claude -p --resume).
func delegateOrigin(runDir string) string {
	own, ok := procid.Harness()
	if !ok {
		return ""
	}
	path := filepath.Join(runDir, delegateHarnessFile)
	pinned := strings.TrimSpace(string(readDelegateTail(path)))
	if pinned == own {
		return delegateOriginWorker
	}
	mark := nestedMark(runDir, own)
	switch {
	case isMarkedNested(mark):
		return delegateOriginNested
	case procid.Alive(pinned):
		markNested(mark)
		return delegateOriginNested
	case pinned != delegateHarnessNext && (pinned != "" || delegateHasEvents(runDir)):
		return "" // the pinned harness is gone, or an older wipnote began this run
	}
	if filelock.WriteFileAtomic(path, []byte(own+"\n"), 0o600) != nil {
		return ""
	}
	return delegateOriginWorker
}

// ExpectDelegateHarness is what delegate boot says before it starts a run's
// harness: the next harness to run a hook is the worker. A person can run the
// boot line again after the first harness quit, and the run then goes on in a
// new process. A worker that still runs keeps its place.
func ExpectDelegateHarness(runDir string) {
	path := filepath.Join(runDir, delegateHarnessFile)
	if procid.Alive(strings.TrimSpace(string(readDelegateTail(path)))) {
		return
	}
	_ = filelock.WriteFileAtomic(path, []byte(delegateHarnessNext+"\n"), 0o600)
}

// nestedMark is the file that marks harness process proc as nested. Its name
// holds the pid and the start time, so a reused pid has no mark. Only hooks of
// that process create it, and they never change it.
func nestedMark(runDir, proc string) string {
	return filepath.Join(runDir, "nested-"+strings.ReplaceAll(proc, "@", "-"))
}

func isMarkedNested(mark string) bool {
	fi, err := os.Lstat(mark)
	return err == nil && fi.Mode().IsRegular()
}

// markNested creates the mark. When it cannot, the process is nested only as
// long as the worker runs.
func markNested(mark string) {
	if f, err := os.OpenFile(mark, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		f.Close()
	}
}

// delegateNested reports a hook of a harness nested in a delegate worker. It
// must not ack the worker's task, bind a session, save a reply or claim the
// worker's item.
func delegateNested(projectDir string) bool {
	dir := delegateRunFolder(projectDir)
	return dir != "" && delegateOrigin(dir) == delegateOriginNested
}

// delegateRunFolder is the run folder this process's environment names, or "".
func delegateRunFolder(projectDir string) string {
	run := strings.TrimSpace(os.Getenv(DelegateRunEnv))
	if projectDir == "" || !delegateRunRe.MatchString(run) {
		return ""
	}
	dir := filepath.Join(projectDir, ".wipnote", "delegate", "runs", run)
	if !plainDir(dir) {
		return ""
	}
	return dir
}

// delegateOwnMax bounds the events file nestedInWorkerSession reads.
const delegateOwnMax = 8 << 20

var delegateNestedField = []byte(`"origin":"` + delegateOriginNested + `"`)

// nestedInWorkerSession reports a nested hook whose session is the worker's
// own (claude -p --resume). Both harnesses then share one transcript, and
// the worker's next Stop or prompt reads it. An end the nested hook read
// would be marked nested and lost to the worker.
//
// The session is the nested harness's own only when every event in its file
// says nested. An event of the worker, one with no origin, a torn line, or a
// file that is missing or too large leaves the transcript to the worker. A
// wrong answer that way can cost the run ledger an end; the other way it
// leaves the worker at idle_shell for good.
func nestedInWorkerSession(projectDir, sessionID string) bool {
	if !delegateNested(projectDir) || !delegateWriterRe.MatchString(sessionID) {
		return false
	}
	path := filepath.Join(delegateRunFolder(projectDir), "events-"+sessionID+".ndjson")
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > delegateOwnMax {
		return true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	for line := range bytes.Lines(data) {
		// A quote inside a JSON string is escaped, so only the field matches.
		if line[0] == '{' && !bytes.Contains(line, delegateNestedField) {
			return true
		}
	}
	return false
}

func delegateHasEvents(runDir string) bool {
	entries, err := os.ReadDir(runDir)
	if err != nil {
		return true // unknown: pin nothing
	}
	for _, e := range entries {
		if isDelegateEventsFile(e) {
			return true
		}
	}
	return false
}

func isDelegateEventsFile(e fs.DirEntry) bool {
	return e.Type().IsRegular() && strings.HasPrefix(e.Name(), "events-") && strings.HasSuffix(e.Name(), ".ndjson")
}
