package hooks

import (
	"os"
	"path/filepath"
	"strings"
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
}

func (t *turnLife) see(l gjson.Result) {
	id, text := l.Get("promptId").String(), lineText(l)
	switch {
	case l.Get("type").String() == "assistant":
		t.over = t.over || t.started && l.Get("isApiErrorMessage").Bool()
	case t.started && strings.HasPrefix(text, "[Request interrupted"):
		t.over = true
	case t.turn != "" && id == t.turn:
		t.started = true
	case text == "" || l.Get("isMeta").Bool() || l.Get("isCompactSummary").Bool():
		// A tool's result, or a line Claude Code wrote inside a turn.
	case t.started:
		t.over = true // the next prompt
	case t.turn == "":
		at := l.Get("timestamp").Time()
		t.started = !at.IsZero() && !at.Before(t.sent.Add(-hookDelay))
	}
}

// lineText is the text of a transcript line, without tool calls and results.
func lineText(l gjson.Result) string {
	content := l.Get("message.content")
	if !content.IsArray() {
		return content.String()
	}
	var b strings.Builder
	for _, part := range content.Array() {
		b.WriteString(part.Get("text").String())
	}
	return b.String()
}

// turnOver reports that the turn the prompt was sent in came to its end. With
// no ids every Stop after the submission counts, because turns run one by one.
func (d delivery) turnOver(f deliveryFacts) bool {
	return d.Ended || f.Stopped && !d.Sent.IsZero() && f.Turn == d.Turn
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
	path := filepath.Join(filepath.Dir(d.Transcript), d.Destination+".jsonl")
	if here && r.transcript != "" {
		path = r.transcript
	}
	life := turnLife{turn: d.Turn, sent: d.Sent}
	if info, err := os.Stat(path); err == nil && r.now.Sub(info.ModTime()) < turnSilence {
		eachTranscriptLine(path, life.see)
	}
	// Without an id the start can be missed. Then only its own session may wait
	// for the Stop, which always comes there.
	return !life.over && (life.started || here && d.Turn == "")
}

// facts completes f with what every change of d by a hook has to know.
func (r *recovery) facts(d delivery, f deliveryFacts) deliveryFacts {
	f.Now, f.Running = r.now, r.running(d)
	return f
}
