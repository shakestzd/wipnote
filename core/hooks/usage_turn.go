package hooks

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// turnProof is what a transcript proves about one record.
type turnProof struct {
	started  bool // the turn in question reached the model's conversation
	answered bool // the model answered the turn in question
	read     bool // the model read all of the file that holds the prompt
}

// proofBytes is how much of the end of a transcript is searched. Evidence
// further back is not found, and then the prompt is attached again.
const proofBytes = 16 << 20

// turnInQuestion is the turn whose answer moves this record on: the submission
// of the prompt, or for a returned one the turn that told the model.
func (d delivery) turnInQuestion() string {
	if d.State == returned {
		return d.RecallTurn
	}
	return d.Turn
}

// evidence reads the transcript of the session that the record was sent in.
// The prompt's own line names its turn, and an answer belongs to the last
// prompt before it. An API error is no answer.
func (d delivery) evidence(path, dir string) (proof turnProof) {
	turn := d.turnInQuestion()
	if turn == "" || path == "" {
		return proof
	}
	reader := fileReader{name: filepath.Base(d.textPath(dir)), calls: map[string]bool{}}
	current := ""
	eachTranscriptLine(path, func(l gjson.Result) {
		switch classifyLine(l) {
		case lineNone:
		case lineAnswer:
			if d.Cut {
				reader.uses(l)
			}
			if current == turn && !l.Get("isApiErrorMessage").Bool() && l.Get("message.model").String() != "<synthetic>" {
				proof.answered = true
			}
		default: // a user line of any kind
			if id := l.Get("promptId").String(); id != "" {
				current = id
				proof.started = proof.started || id == turn
			}
			if d.Cut {
				reader.results(l)
			}
		}
	})
	proof.read = d.Cut && reader.whole(d.Text)
	return proof
}

// eachTranscriptLine skips lines that cannot be a message without parsing them.
// What the others are is for classifyLine to say.
func eachTranscriptLine(path string, see func(gjson.Result)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	in := bufio.NewReaderSize(f, 1<<16)
	if info, err := f.Stat(); err == nil && info.Size() > proofBytes {
		if _, err := f.Seek(-proofBytes, io.SeekEnd); err != nil {
			return
		}
		_, _ = in.ReadBytes('\n') // the rest of a line whose start is not read
	}
	for {
		line, err := in.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"user"`)) || bytes.Contains(line, []byte(`"assistant"`)) {
			see(gjson.ParseBytes(line))
		}
		if err != nil {
			return
		}
	}
}

// fileReader collects what tools returned for one file.
type fileReader struct {
	name  string
	calls map[string]bool
	text  strings.Builder
}

func (r *fileReader) uses(l gjson.Result) {
	for _, b := range l.Get("message.content").Array() {
		if b.Get("type").String() == "tool_use" && strings.Contains(b.Get("input").Raw, r.name) {
			r.calls[b.Get("id").String()] = true
		}
	}
}

func (r *fileReader) results(l gjson.Result) {
	for _, b := range l.Get("message.content").Array() {
		if b.Get("type").String() != "tool_result" || b.Get("is_error").Bool() || !r.calls[b.Get("tool_use_id").String()] {
			continue
		}
		content := b.Get("content")
		if !content.IsArray() {
			r.text.WriteString(content.String() + "\n")
		}
		for _, part := range content.Array() {
			if content.IsArray() {
				r.text.WriteString(part.Get("text").String() + "\n")
			}
		}
	}
}

// whole reports whether every line of text came back, in order. Reading only a
// part of the file, or a tool that shortened it, leaves a line missing.
func (r *fileReader) whole(text string) bool {
	rest := r.text.String()
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		at := strings.Index(rest, line)
		if at < 0 {
			return false
		}
		rest = rest[at+len(line):]
	}
	return true
}

// textPath holds a copy of a long prompt as plain text, for the model to read.
// It exists only while the record can still be delivered.
func (d delivery) textPath(dir string) string {
	return strings.TrimSuffix(d.path(dir), ".json") + ".txt"
}

// withEvidence adds to f what this hook and the transcript prove about d.
func (r *recovery) withEvidence(d delivery, transcript string, f deliveryFacts) deliveryFacts {
	proof := d.evidence(transcript, r.dir)
	f.Turn, f.Stopped, f.OtherTurn = r.turn, r.at == atStop, r.otherTurn(d)
	f.Started, f.Answered, f.Read = proof.started, proof.answered, proof.read
	return r.facts(d, f)
}

// kept reports that the person took the prompt back, in either session.
func (r *recovery) kept(d delivery) bool {
	return keptSession(r.dir, d.Source) || keptSession(r.dir, r.sid) || d.Destination != "" && keptSession(r.dir, d.Destination)
}

// over reports that a record may no longer refuse a prompt. It asks nothing of
// the store, so a record that cannot be written cannot block for ever.
func (r *recovery) over(d delivery) bool {
	return d.ID == "" || d.terminal() || d.expired(r.now) || r.kept(d)
}

// recent limits a refusal that comes once per record. Recording that it came
// can fail, and then it ends by itself.
func (r *recovery) recent(d delivery) bool { return r.now.Sub(d.Changed) <= freshStartWindow }

// modelMayHold is the one rule for whether the model in the destination may
// have the prompt's text. It gets there in a response of ours (Attached, set
// before the response is written, so also when the output is lost) or as the
// submission itself (Sent). Written alone is no way: the start response of an
// automatic move holds only the handoff, and one with the text is Attached.
func (d delivery) modelMayHold() bool { return d.Attached || !d.Sent.IsZero() }

// needsRecall: the model in sid may hold the text of a prompt that was taken
// back, and no turn is known to have told it so.
func (d delivery) needsRecall(sid string) bool {
	return d.State == returned && d.modelMayHold() && !d.Recalled && d.Destination == sid
}

const recallNotice = "The held prompt that wipnote showed in this session was taken back. Do not start it or go on with it, even if this message says to continue. Run it only if the person sends its text again."

// KeepNotice is what the output of `wipnote usage keep` has to tell the model in
// sid, or "". Claude Code answers that command in a turn no hook can warn.
func KeepNotice(dir, sid string) string {
	d, _ := findIncoming(dir, sid)
	if reconcile(d, deliveryFacts{Cancel: true}).needsRecall(sid) {
		return recallNotice
	}
	return ""
}

// recall tells the model that a prompt it may hold is no longer to be run. The
// same text again is a new request, so then it says nothing. Either way the
// receipt names this turn, and only what becomes of the turn ends the notice.
func (r *recovery) recall(d delivery) {
	if !d.needsRecall(r.sid) || r.at != atStart && r.at != atPrompt {
		return
	}
	c := deliveryReceipt{dir: r.dir, source: d.Source, id: d.ID, facts: deliveryFacts{Recall: true, Turn: r.turn}}
	if c.facts.Resent = r.at == atPrompt && d.is(r.prompt); !c.facts.Resent {
		c.text = recallNotice
		r.context(c.text)
	}
	if r.at == atPrompt {
		r.fx.receipts = append(r.fx.receipts, c)
	}
}

// mayBlock is over for the source session, whose own keep was checked before.
func (d delivery) mayBlock(now time.Time) bool { return d.ID != "" && !d.expired(now) }
