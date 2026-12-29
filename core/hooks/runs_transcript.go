package hooks

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/runledger"
)

// The end of a Claude Code background task is a <task-notification> in the
// session transcript; no hook fires for it. Stop and UserPromptSubmit read the
// transcript from the offset the previous pass saved, at most
// runTranscriptChunkBytes per pass, and append one end event per
// notification. The offset lives in the gitignored session folder.

// runPass bounds one pass: bytes of transcript read, and ends processed
// (each end may read its output file). A long backlog (a resumed session with
// no saved offset) is caught up over several turns. UserPromptSubmit is
// synchronous, so its pass is much smaller than Stop's. Measured on a 10MB
// transcript with a notification every 100 lines and 256KB output files
// (BenchmarkSyncTranscriptRuns_FirstRead): about 70ms for a 4MB pass, about
// 10ms for a 512KB pass.
type runPass struct {
	bytes int64
	ends  int
}

var (
	runStopChunkBytes   int64 = 4 << 20
	runPromptChunkBytes int64 = 512 << 10
	runPromptMaxEnds          = 8

	runStopPass   = runPass{bytes: runStopChunkBytes, ends: 1 << 20}
	runPromptPass = runPass{bytes: runPromptChunkBytes, ends: runPromptMaxEnds}
)

const runOffsetFile = ".runs-transcript-offset"

// workerStopBytes bounds the transcript one Stop of a delegate worker reads.
// The last pass can run a little over it.
var workerStopBytes int64 = 256 << 20

// syncTranscriptRunsAtStop is Stop's reader. A session makes one pass and
// catches up over its next turns. A delegate worker reads up to 256MB: its
// whole job can be one turn, longer than one pass, and no later hook may
// come. A shell's end left unread would keep the worker at idle_shell for
// good. The bound counts bytes, not passes: a pass ends at
// its last whole line and can cover much less than its size.
func syncTranscriptRunsAtStop(event *CloudEvent, projectDir, sessionID string) {
	read := syncTranscriptRunsFor(event, projectDir, sessionID, runStopPass)
	if !inDelegateWorker(event) {
		return
	}
	for total := read; read > 0 && total < workerStopBytes; total += read {
		// Not syncTranscriptRuns: the session can become the worker's between
		// two passes of a nested Stop, so each pass asks whose it is.
		read = syncTranscriptRunsFor(event, projectDir, sessionID, runStopPass)
	}
}

// syncTranscriptRunsFor runs one bounded pass for a Claude hook event and
// returns how many bytes it moved on in the transcript. A harness nested in a
// delegate worker leaves the worker's own transcript to the worker.
func syncTranscriptRunsFor(event *CloudEvent, projectDir, sessionID string, pass runPass) int64 {
	if event == nil || event.Harness != HarnessClaude || event.TranscriptPath == "" {
		return 0
	}
	if inDelegateWorker(event) && nestedInWorkerSession(projectDir, sessionID) {
		return 0
	}
	_, read := syncTranscriptRuns(projectDir, sessionID, event.TranscriptPath, pass)
	return read
}

// SyncTranscriptRuns appends an end event for every task-notification written
// to the transcript since the last pass and returns how many it appended. It
// is also the on-demand reader for commands that want ends up to date.
func SyncTranscriptRuns(projectDir, sessionID, transcriptPath string) int {
	n, _ := syncTranscriptRuns(projectDir, sessionID, transcriptPath, runStopPass)
	return n
}

// syncTranscriptRuns returns how many ends one pass appended, and how many
// bytes it moved on in the transcript: 0 when it read nothing new or could
// not save where it stopped, since the next pass would read the same lines.
func syncTranscriptRuns(projectDir, sessionID, transcriptPath string, pass runPass) (ends int, read int64) {
	if projectDir == "" || sessionID == "" || transcriptPath == "" {
		return 0, 0
	}
	offsetPath := filepath.Join(projectDir, ".wipnote", "sessions", sessionID, runOffsetFile)
	offset := readRunOffset(offsetPath)
	buf, next, err := ingest.ReadTranscriptChunk(transcriptPath, offset, pass.bytes)
	if err != nil {
		return 0, 0
	}
	notes := ingest.ParseTaskNotificationsN(buf, pass.ends)
	if len(notes) == pass.ends && pass.ends > 0 {
		// Stop after the last end this pass may process; the next pass
		// resumes at the following line. buf ends at next.
		next = next - int64(len(buf)) + int64(notes[len(notes)-1].LineEnd)
	}
	for _, note := range notes {
		recordDelegateTaskEnd(projectDir, sessionID, note)
		for _, task := range note.TaskIDs {
			note.TaskID = task
			appendRunEvent(projectDir, notificationEnd(projectDir, sessionID, note))
			ends++
		}
	}
	if next == offset || writeRunOffset(offsetPath, next) != nil {
		return ends, 0
	}
	if next < offset {
		return ends, next // the transcript was rewritten and read from its start
	}
	return ends, next - offset
}

// notificationEnd turns one notification into an end event. The output file
// is summarised for shells and monitors; a subagent's output file is its
// transcript, which has no meaningful last line.
func notificationEnd(projectDir, sessionID string, note ingest.TaskNotification) runledger.Event {
	at := note.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	e := runledger.Event{
		RunID: runIDFor(sessionID, note.ToolUseID, note.TaskID), Phase: runledger.PhaseEnd, At: at,
		TaskID: note.TaskID, ToolUseID: note.ToolUseID, Kind: note.Kind,
		Description: runledger.Truncate(runledger.Clean(note.Description, projectDir), 200),
		Status:      runledger.MapStatus(note.Status, note.Exit), Exit: note.Exit,
		LogPath: runledger.StoredPath(note.OutputFile, projectDir),
		Session: sessionID, Harness: HarnessClaude.String(),
	}
	if note.Kind != runledger.KindSubagent && note.OutputFile != "" {
		last, first := runledger.SummarizeFile(note.OutputFile)
		e.LastLine, e.FirstError = runledger.Clean(last, projectDir), runledger.Clean(first, projectDir)
	}
	return e
}

func readRunOffset(path string) int64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func writeRunOffset(path string, offset int64) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strconv.FormatInt(offset, 10)+"\n"), 0o644)
}
