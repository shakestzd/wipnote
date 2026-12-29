package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/runledger"
)

// A tool call of a worker can resume the worker's own live session
// (claude -p --resume). Both harnesses then share one session id, one
// transcript and one saved offset. The end of the worker's background shell
// must count, whichever of them runs its hook first.

const shellDone = `Background command "gate" completed (exit code 0)`

// shellEnds lists "<sid> <origin>" of every tool_end of call toolUseID in the
// run folder, whichever session wrote it.
func shellEnds(t *testing.T, runDir, toolUseID string) string {
	t.Helper()
	var out []string
	files, _ := filepath.Glob(filepath.Join(runDir, "events-*.ndjson"))
	for _, f := range files {
		for _, l := range readDelegateLines(t, f) {
			if l["kind"] == "tool_end" && l["tool_use_id"] == toolUseID {
				origin, _ := l["origin"].(string)
				out = append(out, l["sid"].(string)+" "+origin)
			}
		}
	}
	return strings.Join(out, ", ")
}

// ledgerEnds lists "<session> <task>" of every end in the run ledger.
func ledgerEnds(t *testing.T, project string) string {
	t.Helper()
	evs, err := runledger.NewStore(filepath.Join(project, ".wipnote")).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range evs {
		if e.Phase == runledger.PhaseEnd {
			out = append(out, e.Session+" "+e.TaskID)
		}
	}
	return strings.Join(out, ", ")
}

func wantEnds(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: ends %q, want %q", what, got, want)
	}
}

func shellTranscript(t *testing.T, task, toolUseID string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	appendFile(t, path, notificationLine(task, toolUseID, "", "completed", shellDone))
	return path
}

func TestNestedResume_WorkerShellEndCounts(t *testing.T) {
	for _, nested := range []string{"Stop", "UserPromptSubmit"} {
		for _, worker := range []string{"Stop", "UserPromptSubmit"} {
			t.Run("nested "+nested+" then worker "+worker, func(t *testing.T) {
				project, runDir, _ := delegateWorker(t)
				transcript := shellTranscript(t, "b1", "tu-1")
				workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
				nestedHook(t, project, nestCall{SID: "w1", Kind: nested, Transcript: transcript})
				for range 2 { // the second hook finds nothing new
					workerHook(t, project, nestCall{SID: "w1", Kind: worker, Transcript: transcript})
				}
				wantEnds(t, "run folder", shellEnds(t, runDir, "tu-1"), "w1 worker")
				wantEnds(t, "run ledger", ledgerEnds(t, project), "w1 b1")
			})
		}
	}
}

// The other order: the worker read the end, and the nested hook adds none.
func TestNestedResume_AfterTheWorkerRead(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	transcript := shellTranscript(t, "b1", "tu-1")
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	workerHook(t, project, nestCall{SID: "w1", Kind: "Stop", Transcript: transcript})
	nestedHook(t, project, nestCall{SID: "w1", Kind: "Stop", Transcript: transcript})
	wantEnds(t, "run folder", shellEnds(t, runDir, "tu-1"), "w1 worker")
	wantEnds(t, "run ledger", ledgerEnds(t, project), "w1 b1")
}

// Nobody else reads the transcript of a nested session with its own id, so
// that session must record its ends.
func TestNestedOwnSession_KeepsItsLedgerEnds(t *testing.T) {
	for _, kind := range []string{"Stop", "UserPromptSubmit"} {
		t.Run(kind, func(t *testing.T) {
			project, runDir, _ := delegateWorker(t)
			workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
			h := startHarness(t, project)
			h.hook(nestCall{SID: "n1", Kind: "session_start"})
			for range 2 {
				h.hook(nestCall{SID: "n1", Kind: kind, Transcript: shellTranscript(t, "b7", "tu-7")})
			}
			h.quit()
			wantEnds(t, "run folder", shellEnds(t, runDir, "tu-7"), "n1 nested")
			wantEnds(t, "run ledger", ledgerEnds(t, project), "n1 b7")
		})
	}
}

// A person can /resume, in the worker, a session that a nested harness began.
// From then on it is the worker's own.
func TestNestedResume_OfASessionTheWorkerTookOver(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	transcript := shellTranscript(t, "b1", "tu-1")
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	nestedHook(t, project, nestCall{SID: "n1", Kind: "session_start"})
	workerHook(t, project, nestCall{SID: "n1", Kind: "session_start"})
	nestedHook(t, project, nestCall{SID: "n1", Kind: "Stop", Transcript: transcript})
	workerHook(t, project, nestCall{SID: "n1", Kind: "Stop", Transcript: transcript})
	wantEnds(t, "run folder", shellEnds(t, runDir, "tu-1"), "n1 worker")
	wantEnds(t, "run ledger", ledgerEnds(t, project), "n1 b1")
}

// When the events do not show whose session it is, the nested hook leaves the
// end to the worker. Read here it would be lost to the worker for good.
func TestNestedResume_UnclearIsLeftToTheWorker(t *testing.T) {
	nestedLine := `{"v":1,"seq":2,"run":"x","kind":"stop","sid":"w1","origin":"nested"}` + "\n"
	for name, events := range map[string]string{
		"an event with no origin": nestedLine + `{"v":1,"seq":3,"run":"x","kind":"stop","sid":"w1"}` + "\n",
		"a torn line":             nestedLine + `{"v":1,"seq":3,"run":"x","ki` + "\n#torn\n",
		"more than one read":      strings.Repeat(nestedLine, 8<<20/len(nestedLine)+1),
	} {
		t.Run(name, func(t *testing.T) {
			project, runDir, _ := delegateWorker(t)
			transcript := shellTranscript(t, "b1", "tu-1")
			workerHook(t, project, nestCall{SID: "w0", Kind: "session_start"})
			if err := os.WriteFile(filepath.Join(runDir, "events-w1.ndjson"), []byte(events), 0o600); err != nil {
				t.Fatal(err)
			}
			nestedHook(t, project, nestCall{SID: "w1", Kind: "Stop", Transcript: transcript})
			wantEnds(t, "after the nested Stop", ledgerEnds(t, project), "")
			workerHook(t, project, nestCall{SID: "w1", Kind: "Stop", Transcript: transcript})
			wantEnds(t, "run folder", shellEnds(t, runDir, "tu-1"), "w1 worker")
			wantEnds(t, "run ledger", ledgerEnds(t, project), "w1 b1")
		})
	}
}

// A long Stop makes several passes, and the session can become the worker's
// between two of them. So the nested hook asks before every pass. Here the
// end that its first pass writes takes the events file over the limit, which
// changes the answer with no timing involved.
func TestNestedStop_AsksAgainBeforeEachPass(t *testing.T) {
	project, runDir, _ := delegateWorker(t)
	workerHook(t, project, nestCall{SID: "w1", Kind: "session_start"})
	line := `{"v":1,"seq":2,"run":"x","kind":"stop","sid":"n1","origin":"nested"}` + "\n"
	// The stop event of about 120 bytes still fits. The end after it does not.
	seed := strings.Repeat(line, (8<<20-200)/len(line))
	seed += strings.Repeat("\n", 8<<20-200-len(seed))
	if err := os.WriteFile(filepath.Join(runDir, "events-n1.ndjson"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	transcript := shellTranscript(t, "b1", "tu-1")
	filler := `{"type":"user","message":{"content":"` + strings.Repeat("x", 1000) + `"}}` + "\n"
	appendFile(t, transcript, strings.Repeat(filler, 5<<20/len(filler))) // more than one 4MB pass
	appendFile(t, transcript, notificationLine("b2", "tu-2", "", "completed", shellDone))

	nestedHook(t, project, nestCall{SID: "n1", Kind: "Stop", Transcript: transcript})
	wantEnds(t, "first pass", shellEnds(t, runDir, "tu-1"), "n1 nested")
	wantEnds(t, "later pass", shellEnds(t, runDir, "tu-2"), "")
	workerHook(t, project, nestCall{SID: "n1", Kind: "Stop", Transcript: transcript})
	wantEnds(t, "the worker's Stop", shellEnds(t, runDir, "tu-2"), "n1 worker")
	wantEnds(t, "run ledger", ledgerEnds(t, project), "n1 b1, n1 b2")
}
