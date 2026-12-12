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

// Clipper streams output to a log file while it keeps everything in memory
// up to the limits, and only the head and a ring of the tail past them, so
// memory stays bounded however much a command prints.
type Clipper struct {
	lim     ClipLimits
	log     *os.File
	path    string
	partial []byte
	all     [][]byte // every line while under the limits
	head    [][]byte
	ring    [][]byte
	ringAt  int
	lines   int
	bytes   int64
	over    bool
}

// NewClipper opens a new log file under dir.
func NewClipper(dir string, lim ClipLimits) (*Clipper, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	pruneClips(dir, 7*24*time.Hour)
	id := time.Now().UTC().Format("20060102-150405") + "-" + strconv.Itoa(os.Getpid())
	path := filepath.Join(dir, id+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &Clipper{lim: lim, log: f, path: path}, nil
}

// Write implements io.Writer.
func (c *Clipper) Write(p []byte) (int, error) {
	_, _ = c.log.Write(p) // the file is the recovery copy; keep going if it fails
	c.bytes += int64(len(p))
	data := append(c.partial, p...)
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		c.addLine(append([]byte(nil), data[:i]...))
		data = data[i+1:]
	}
	c.partial = append(c.partial[:0], data...)
	return len(p), nil
}

func (c *Clipper) addLine(line []byte) {
	c.lines++
	if !c.over {
		c.all = append(c.all, line)
		if c.lines > c.lim.MaxLines || c.bytes > int64(c.lim.MaxBytes) {
			c.spill()
		}
		return
	}
	c.push(line)
}

// spill switches from keeping everything to keeping head and tail.
func (c *Clipper) spill() {
	c.over = true
	n := min(c.lim.Head, len(c.all))
	c.head = c.all[:n]
	rest := c.all[n:]
	c.all = nil
	c.ring = make([][]byte, 0, c.lim.Tail)
	for _, l := range rest {
		c.push(l)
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
// to w, and keeps or removes the log file.
func (c *Clipper) Finish(w io.Writer) ClipResult {
	if len(c.partial) > 0 {
		c.addLine(c.partial)
		c.partial = nil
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
		for _, l := range c.all {
			bw.Write(l)
			bw.WriteByte('\n')
		}
		return res
	}
	tail := c.orderedTail()
	res.Clipped, res.Path = true, c.path
	res.Omitted = c.lines - len(c.head) - len(tail)
	var kept int64
	for _, l := range c.head {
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
