package usage

import (
	"bytes"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// TailBudget bounds a tail read: hooks and the status line call it on every
// turn, so it must stay fast on a 1 GB transcript.
type TailBudget struct {
	MaxBytes int64         // stop after reading this much from the end
	Deadline time.Duration // stop after this long
	Calls    int           // how many distinct recent calls to collect
}

// DefaultTailBudget reads at most 8 MiB or 150 ms from the end.
var DefaultTailBudget = TailBudget{MaxBytes: 8 << 20, Deadline: 150 * time.Millisecond, Calls: 12}

// TailState is what the end of a transcript says about the session now.
type TailState struct {
	Last    Call // the most recent main-chain call
	Found   bool
	OneHour bool // a recent call wrote to the 1-hour cache
	Partial bool // the budget ran out before Calls calls were found

	compacted  bool  // the context was compacted after Last
	postTokens int64 // its size after that; 0 when the transcript does not say
}

// Context is the session's current context in tokens, 0 when unknown.
func (s TailState) Context() int64 {
	if s.compacted {
		return s.postTokens // Last describes a context that is gone
	}
	return s.Last.Context()
}

// IsSubagentTranscript reports whether path is a subagent's own transcript
// (…/subagents/agent-*.jsonl). Those never trigger main-session actions.
func IsSubagentTranscript(path string) bool {
	p := strings.ReplaceAll(path, `\`, "/")
	return strings.Contains(p, "/subagents/")
}

// Tail reads the transcript backwards from its end in chunks and returns the
// latest main-chain call. It never reads more than b.MaxBytes or runs longer
// than b.Deadline, whatever the file size.
func Tail(path string, b TailBudget) (TailState, error) {
	var st TailState
	f, err := os.Open(path)
	if err != nil {
		return st, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return st, err
	}
	start := time.Now()
	t := tailReader{f: f, pos: info.Size(), chunk: 256 << 10}
	seen := map[string]bool{}
	calls, boundary := false, false // what was found so far
	for read := int64(0); read < b.MaxBytes && time.Since(start) < b.Deadline; {
		lines, n, done := t.next()
		read += n
		for _, line := range lines {
			if !boundary { // only the newest boundary counts
				boundary = st.noteCompaction(line)
			}
			if !calls { // older calls must not change st
				calls = collectTailCall(&st, seen, line) && len(seen) >= b.Calls
			}
			if calls && boundary {
				return st, nil
			}
		}
		if done {
			return st, nil
		}
	}
	st.Partial = !calls
	return st, nil
}

var compactMarker = []byte(`"compact_boundary"`)

// noteCompaction reports whether line is a main-chain compaction, and records
// it when it came after st.Last. Claude Code may write the kept calls again
// after the boundary, so a call that follows it can still be older.
func (st *TailState) noteCompaction(line []byte) bool {
	if !bytes.Contains(line, compactMarker) {
		return false
	}
	r := gjson.ParseBytes(line)
	if r.Get("type").String() != "system" || r.Get("subtype").String() != "compact_boundary" || r.Get("isSidechain").Bool() {
		return false
	}
	at, _ := time.Parse(time.RFC3339Nano, r.Get("timestamp").String())
	kept := !st.Last.Time.IsZero() && st.Last.Time.Before(at)
	if !st.Found || kept {
		st.compacted, st.postTokens = true, r.Get("compactMetadata.postTokens").Int()
	}
	return true
}

// collectTailCall folds one line into st. It reports whether the line was a
// new main-chain call.
func collectTailCall(st *TailState, seen map[string]bool, line []byte) bool {
	c, ok := ParseCall(line)
	if !ok || c.Sidechain {
		return false
	}
	key := c.ID
	if key == "" {
		key = "t" + strconv.FormatInt(c.Time.UnixNano(), 10)
	}
	if seen[key] {
		return false
	}
	seen[key] = true
	if !st.Found {
		st.Last, st.Found = c, true
	}
	if c.Cache1h > 0 {
		st.OneHour = true
	}
	return true
}

// folderBudget bounds LastFolder. A person waits for it once, and the folder
// may be recorded far from the end.
var folderBudget = TailBudget{MaxBytes: 256 << 20, Deadline: 2 * time.Second}

// LastFolder returns the newest folder the session itself worked in that keep
// accepts, or "". Folders of its subagents do not count. keep is asked once
// for each folder, and not at all after the deadline, because it may be slow.
func LastFolder(path string, keep func(dir string) bool) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	start := time.Now()
	expired := func() bool { return time.Since(start) >= folderBudget.Deadline }
	t := tailReader{f: f, pos: info.Size(), chunk: 256 << 10}
	asked := map[string]bool{"": true}
	for read := int64(0); read < folderBudget.MaxBytes && !expired(); {
		lines, n, done := t.next()
		read += n
		for _, line := range lines {
			r := gjson.GetManyBytes(line, "cwd", "isSidechain")
			dir := r[0].String()
			if r[1].Bool() || asked[dir] {
				continue
			}
			if expired() {
				return ""
			}
			if asked[dir] = true; keep(dir) {
				return dir
			}
		}
		if done {
			break
		}
	}
	return ""
}

// maxTailLine is the longest line kept while reading backwards. Assistant
// lines that carry usage are small; longer lines are tool output.
const maxTailLine = 4 << 20

// tailReader yields whole lines from the end of a file towards its start.
type tailReader struct {
	f     io.ReaderAt
	pos   int64
	chunk int64
	carry []byte // the start of a line whose beginning is not read yet
}

// next reads one chunk before pos and returns its complete lines, newest
// first, the bytes read, and whether the start of the file was reached.
func (t *tailReader) next() ([][]byte, int64, bool) {
	size := min(t.chunk, t.pos)
	if size <= 0 {
		return t.flush(), 0, true
	}
	buf := make([]byte, size, size+int64(len(t.carry)))
	t.pos -= size
	if _, err := t.f.ReadAt(buf, t.pos); err != nil && err != io.EOF {
		return nil, size, true
	}
	buf = append(buf, t.carry...)
	first := bytes.IndexByte(buf, '\n')
	if first < 0 && t.pos > 0 {
		t.carry = buf // one line longer than the chunk: keep reading
		if len(buf) > maxTailLine {
			t.carry = nil // a huge tool result, never a usage line: stop copying it
		}
		return nil, size, false
	}
	var head []byte
	if t.pos > 0 {
		head, buf = buf[:first], buf[first+1:]
	}
	t.carry = head
	lines := splitLinesNewestFirst(buf)
	if t.pos == 0 {
		lines = append(lines, t.flush()...)
	}
	return lines, size, t.pos == 0
}

func (t *tailReader) flush() [][]byte {
	if len(t.carry) == 0 {
		return nil
	}
	c := t.carry
	t.carry = nil
	return [][]byte{c}
}

func splitLinesNewestFirst(buf []byte) [][]byte {
	parts := bytes.Split(buf, []byte{'\n'})
	out := make([][]byte, 0, len(parts))
	for i := len(parts) - 1; i >= 0; i-- {
		if len(bytes.TrimSpace(parts[i])) > 0 {
			out = append(out, parts[i])
		}
	}
	return out
}
