package hooks

import (
	"os"
	"path/filepath"
	"time"

	"github.com/tidwall/gjson"
)

// turnSilence is how long a transcript may get no line before its open turn
// counts as dead. A killed session never closes its turn. A subagent can keep
// the main transcript silent for much longer than the record may wait.
const turnSilence = time.Hour

// hookDelay is how much earlier than our hook Claude Code may date a prompt.
const hookDelay = 2 * time.Second

// turnLife follows one turn through the lines of a transcript. Without an id
// the turn is the first prompt at the time it was sent.
type turnLife struct {
	turn          string
	sent          time.Time
	started, over bool
	other         bool // another turn opened after it, or in its place
}

func (t *turnLife) see(l gjson.Result) {
	kind := classifyLine(l)
	opens := kind == linePrompt || kind == lineReport
	switch {
	case kind == lineNone:
	case t.owns(l, kind):
		t.started, t.other = true, false
	case !t.started:
		t.other = t.other || opens && t.inTime(l)
	case opens:
		t.over, t.other = true, true
	case kind == lineStopped, kind == lineAnswer && l.Get("isApiErrorMessage").Bool():
		t.over = true
	}
}

// owns reports that the line belongs to the turn by its id, or opens it.
func (t *turnLife) owns(l gjson.Result, kind lineKind) bool {
	if t.turn != "" {
		return l.Get("promptId").String() == t.turn && !(t.started && kind == lineStopped)
	}
	return !t.started && kind == linePrompt && t.inTime(l)
}

func (t *turnLife) inTime(l gjson.Result) bool {
	at := l.Get("timestamp").Time()
	return !at.IsZero() && !at.Before(t.sent.Add(-hookDelay))
}

// turnOver reports that the turn the prompt was sent in came to its end. With
// no ids a Stop after the submission counts, because turns run one by one. It
// does not when the transcript shows that another turn opened since.
func (d delivery) turnOver(f deliveryFacts) bool {
	return d.Ended || f.Stopped && !f.OtherTurn && !d.Sent.IsZero() && f.Turn == d.Turn
}

// running reports that the turn the prompt was sent in has started and is not
// known to have ended. It reads the transcript only when the answer matters.
func (r *recovery) running(d delivery) bool {
	if d.Sent.IsZero() || d.Ended || !d.expired(r.now) {
		return false
	}
	here := r.sid == d.Destination
	if here && r.at == atStop {
		return r.turn != d.Turn // that Stop says nothing about this turn
	}
	if here && r.resume {
		return false
	}
	if note, ok := ReadSessionEndNote(r.dir, d.Destination); ok && note.EndTime().After(d.Sent) {
		return false
	}
	life := r.life(d)
	// Without an id the start can be missed. Then only its own session may wait
	// for the Stop, which always comes there.
	return !life.over && (life.started || here && d.Turn == "" && !life.other)
}

// life reads what became of the turn the prompt was sent in. A transcript that
// was silent for too long tells nothing.
func (r *recovery) life(d delivery) turnLife {
	path := filepath.Join(filepath.Dir(d.Transcript), d.Destination+".jsonl")
	if r.sid == d.Destination && r.transcript != "" {
		path = r.transcript
	}
	life := turnLife{turn: d.Turn, sent: d.Sent}
	if info, err := os.Stat(path); err == nil && r.now.Sub(info.ModTime()) < turnSilence {
		eachTranscriptLine(path, life.see)
	}
	return life
}

// otherTurn reports that a Stop without an id ended a turn that is not the
// prompt's, such as the one of a background report.
func (r *recovery) otherTurn(d delivery) bool {
	return r.at == atStop && r.turn == "" && d.Turn == "" && !d.Sent.IsZero() && !d.Ended && r.life(d).other
}

// facts completes f with what every change of d by a hook has to know.
func (r *recovery) facts(d delivery, f deliveryFacts) deliveryFacts {
	f.Now, f.Running = r.now, r.running(d)
	return f
}
