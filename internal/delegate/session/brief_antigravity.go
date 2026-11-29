package session

import (
	"context"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

// An agy worker boots with no first prompt (bug-dbcf915b). agy 1.5.20 runs
// the prompt of -i behind its folder-trust dialog: tools ran and files were
// written before the person answered. So the brief waits in the inbox, and
// wipnote types it only once agy shows its empty input box, which it draws
// after the dialog is gone. wipnote never answers the dialog.

// BriefWait is how long spawn looks for the agy input box before it returns
// with the brief still held. A later wait or watch delivers it.
const BriefWait = 20 * time.Second

// briefHeld reports an agy worker whose brief is still in the inbox, neither
// typed nor acked.
func briefHeld(d Deps, info Info) (task, bool) {
	if info.Harness != HarnessAntigravity || info.ResumeSession != "" || d.Herdr == nil || info.Pane == "" {
		return task{}, false
	}
	t, ok := newestTask(d.Store, info.Name, info.Run)
	if !ok || t.turn != 1 || t.acked || t.msg.Hinted {
		return task{}, false
	}
	return t, true
}

// deliverBrief types a held brief into an agy worker that shows no dialog
// and an empty input box. It reports whether it typed the brief. The check
// and the typing run under the send lock, so two commands never type it
// twice.
func deliverBrief(ctx context.Context, d Deps, info Info) bool {
	if _, held := briefHeld(d, info); !held {
		return false
	}
	pane := herdr.PaneID(info.Pane)
	if agyDialogOverBoundWorker(ctx, d, pane) != "" {
		return false
	}
	if in := ReadWorkerInput(ctx, d.Herdr, info.Harness, pane); !in.Read || in.Draft() {
		return false
	}
	if ok, _ := ownPane(ctx, d.Herdr, info); !ok {
		return false
	}
	t, _ := briefHeld(d, info)
	if t.mb == nil {
		return false
	}
	release := filelock.Guard(filepath.Join(t.mb.Dir(), sendLock))
	defer release()
	t, held := briefHeld(d, info) // read again under the lock
	if !held {
		return false
	}
	if err := d.Herdr.Prompt(ctx, info.Pin(), TaskPreamble(info, t.mb.Dir())+t.msg.Body); err != nil {
		return false
	}
	_, _ = t.mb.MarkHinted(t.msg)
	return true
}

// awaitBrief is spawn's bounded try: it looks for the input box until the
// brief is typed, a dialog shows, or wait passes. It reports whether the
// brief is still held and, when a dialog holds it, the dialog's detail.
func awaitBrief(ctx context.Context, d Deps, info Info, wait, poll time.Duration) (held bool, why string) {
	if _, ok := briefHeld(d, info); !ok {
		return false, ""
	}
	if poll <= 0 {
		poll = DefaultPoll
	}
	deadline := time.Now().Add(wait)
	for {
		if deliverBrief(ctx, d, info) {
			return false, ""
		}
		if dlg := agyDialogOverBoundWorker(ctx, d, herdr.PaneID(info.Pane)); dlg != "" {
			return true, Ready(Observation{Dialog: dlg}).Detail + "; the brief is held, and delegate wait types it once the dialog is gone"
		}
		if !time.Now().Before(deadline) || sleepCtx(ctx, poll) != nil {
			return true, "agy showed no input box yet; the brief is held, and delegate wait types it"
		}
	}
}

// agyResumedAtInputBox lets send reach a resumed agy worker (bug-9fc6f136).
// A resume boots with no first prompt, and agy binds at its first prompt
// hook, so the run stays unbound and would refuse every send. The empty
// input box, read with no dialog over it, is the sign that agy is up: send
// then treats the worker as bound, and the task it types brings the bind.
// A fresh worker is left alone: its held brief is its first prompt.
func agyResumedAtInputBox(info Info, o Observation, in Input) Observation {
	if info.Harness != HarnessAntigravity || info.ResumeSession == "" || o.Bound {
		return o
	}
	if workerLost(o) || o.Dialog != "" || !in.Read || in.Draft() {
		return o
	}
	o.Bound = true
	return o
}
