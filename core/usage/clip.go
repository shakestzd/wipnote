package usage

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ClipLimits say when output is big enough to clip and how much to keep.
type ClipLimits struct {
	Head, Tail int // lines kept from the start and the end
	MaxLines   int // output at or under both maxima passes through untouched
	MaxBytes   int
	LineBytes  int // a kept line longer than this is cut (the file keeps it whole)
}

// LimitsFrom builds clip limits from config.
func LimitsFrom(c Config) ClipLimits {
	return ClipLimits{Head: c.ClipHeadLines, Tail: c.ClipTailLines, MaxLines: c.ClipMaxLines, MaxBytes: c.ClipMaxBytes, LineBytes: 600}
}

// ClipResult is what a clip did.
type ClipResult struct {
	Clipped    bool
	Lines      int
	Bytes      int64
	Omitted    int   // lines left out of what the model sees
	SavedBytes int64 // bytes left out
	Path       string
}

// Clipper streams output to a log file. It keeps every line in memory up to
// the limits and only the head and a ring of the tail past them, each stored
// line cut to what could be shown, so memory stays bounded however much a
// command prints and however long its lines are. With StreamTo, head lines
// are written out as they arrive, so a command that is killed before it ends
// still leaves its first lines behind.
type Clipper struct {
	lim      ClipLimits
	log      *os.File
	path     string
	out      io.Writer
	partial  []byte   // the unterminated line so far, cut at keepCap
	partLen  int      // its real length
	all      [][]byte // every line while under the limits
	head     [][]byte
	ring     [][]byte
	ringAt   int
	streamed int // head lines already written to out
	lines    int
	bytes    int64
	over     bool
	noEOL    bool // the output did not end with a newline
	streamOK bool // streaming has not stopped yet
}

// NewClipper opens a new log file under dir.
func NewClipper(dir string, lim ClipLimits) (*Clipper, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	pruneClips(dir, 7*24*time.Hour)
	id := time.Now().UTC().Format("20060102-150405") + "-" + strconv.Itoa(os.Getpid())
	path := filepath.Join(dir, id+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &Clipper{lim: lim, log: f, path: path, streamOK: true}, nil
}

// StreamTo writes head lines to w as they arrive. Finish must then get the
// same w.
func (c *Clipper) StreamTo(w io.Writer) { c.out = w }

// keepCap is how much of a line is worth holding: while under the limits a
// line longer than MaxBytes means the output is over anyway; past them only
// LineBytes of it can be shown.
func (c *Clipper) keepCap() int {
	if c.over && c.lim.LineBytes > 0 {
		return c.lim.LineBytes + 1
	}
	return max(c.lim.MaxBytes, c.lim.LineBytes) + 1
}

// Write implements io.Writer. It scans only the new bytes, so a long line
// costs linear time.
func (c *Clipper) Write(p []byte) (int, error) {
	n := len(p)
	_, _ = c.log.Write(p) // the file is the recovery copy; keep going if it fails
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		chunk := p
		if i >= 0 {
			chunk = p[:i]
		}
		if room := c.keepCap() - len(c.partial); room > 0 {
			c.partial = append(c.partial, chunk[:min(room, len(chunk))]...)
		}
		c.partLen += len(chunk)
		c.bytes += int64(len(chunk)) // counted as lines are read, so a big write cannot spill early
		if i < 0 {
			break
		}
		c.bytes++
		c.addLine(c.takePartial())
		p = p[i+1:]
	}
	return n, nil
}

func (c *Clipper) takePartial() []byte {
	line := append([]byte(nil), c.partial...)
	c.partial, c.partLen = c.partial[:0], 0
	return line
}

func (c *Clipper) addLine(line []byte) {
	c.lines++
	if c.over {
		c.push(c.cut(line))
		return
	}
	c.all = append(c.all, line)
	c.stream()
	if c.lines > c.lim.MaxLines || c.bytes > int64(c.lim.MaxBytes) {
		c.spill()
	}
}

// stream writes the newest line out when it is a head line short enough to
// look the same clipped or not. The first line that is not stops streaming,
// so the order is kept.
func (c *Clipper) stream() {
	if c.out == nil || !c.streamOK || c.streamed != len(c.all)-1 {
		return
	}
	line := c.all[len(c.all)-1]
	if c.streamed >= c.lim.Head || (c.lim.LineBytes > 0 && len(line) > c.lim.LineBytes) {
		c.streamOK = false
		return
	}
	_, _ = c.out.Write(append(append([]byte(nil), line...), '\n'))
	c.streamed++
}

// cut keeps at most what writeLine could show of a line, plus one byte so it
// still knows to mark the cut.
func (c *Clipper) cut(line []byte) []byte {
	if c.lim.LineBytes > 0 && len(line) > c.lim.LineBytes+1 {
		return line[:c.lim.LineBytes+1]
	}
	return line
}

// spill switches from keeping everything to keeping head and tail.
func (c *Clipper) spill() {
	c.over = true
	n := max(min(c.lim.Head, len(c.all)), c.streamed)
	c.head = make([][]byte, n)
	for i := range n {
		c.head[i] = c.cut(c.all[i])
	}
	rest := c.all[n:]
	c.all = nil
	c.ring = make([][]byte, 0, max(c.lim.Tail, 0))
	for _, l := range rest {
		c.push(c.cut(l))
	}
	if len(c.partial) > c.keepCap() {
		c.partial = c.partial[:c.keepCap()]
	}
}

func (c *Clipper) push(line []byte) {
	if c.lim.Tail <= 0 {
		return
	}
	if len(c.ring) < c.lim.Tail {
		c.ring = append(c.ring, line)
		return
	}
	c.ring[c.ringAt] = line
	c.ringAt = (c.ringAt + 1) % c.lim.Tail
}

// Finish flushes a last unterminated line, writes what the model should see
// to w (after any head lines already streamed there), and keeps or removes
// the log file.
func (c *Clipper) Finish(w io.Writer) ClipResult {
	if c.partLen > 0 {
		c.noEOL = true
		c.streamOK = false // Finish writes the last line itself, without a newline it never had
		c.addLine(c.takePartial())
	}
	_ = c.log.Close()
	if !c.over && c.bytes > int64(c.lim.MaxBytes) {
		c.spill() // one huge line or a few long ones
	}
	res := ClipResult{Lines: c.lines, Bytes: c.bytes}
	bw := bufio.NewWriter(w)
	defer bw.Flush()
	if !c.over {
		_ = os.Remove(c.path)
		for i := c.streamed; i < len(c.all); i++ {
			bw.Write(c.all[i])
			if i < len(c.all)-1 || !c.noEOL {
				bw.WriteByte('\n')
			}
		}
		return res
	}
	tail := c.orderedTail()
	res.Clipped, res.Path = true, c.path
	res.Omitted = c.lines - len(c.head) - len(tail)
	var kept int64
	for i, l := range c.head {
		if i < c.streamed {
			kept += int64(len(l))
			continue
		}
		kept += c.writeLine(bw, l)
	}
	fmt.Fprintf(bw, "… %d lines omitted …\n", res.Omitted)
	for _, l := range tail {
		kept += c.writeLine(bw, l)
	}
	res.SavedBytes = max(c.bytes-kept, 0)
	fmt.Fprintf(bw, "[wipnote clip: %d of %d lines omitted (%s) · full output: %s · switch off: usage.clip_bash=false]\n",
		res.Omitted, c.lines, humanBytes(res.SavedBytes), c.path)
	return res
}

func (c *Clipper) writeLine(w *bufio.Writer, l []byte) int64 {
	if c.lim.LineBytes > 0 && len(l) > c.lim.LineBytes {
		w.Write(l[:c.lim.LineBytes])
		w.WriteString(" …[line cut]\n")
		return int64(c.lim.LineBytes)
	}
	w.Write(l)
	w.WriteByte('\n')
	return int64(len(l))
}

func (c *Clipper) orderedTail() [][]byte {
	if len(c.ring) < c.lim.Tail {
		return c.ring
	}
	return append(append([][]byte{}, c.ring[c.ringAt:]...), c.ring[:c.ringAt]...)
}

// pruneClips deletes clip logs older than age, so the folder cannot grow
// without bound. Best effort.
func pruneClips(dir string, age time.Duration) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-age)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return trimFloat(float64(n)/(1<<20), 1) + " MB"
	case n >= 1<<10:
		return trimFloat(float64(n)/(1<<10), 0) + " KB"
	default:
		return strconv.FormatInt(n, 10) + " B"
	}
}

func trimFloat(v float64, prec int) string {
	s := strconv.FormatFloat(v, 'f', prec, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}
