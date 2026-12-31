package render

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// ViewOptions tunes View.
type ViewOptions struct {
	Poll time.Duration // how often the run folder is read; 400ms when zero
	// Asks, when set, lists an interactive run's pending asks (hook asks
	// and outbox q-files, D7); each new set is printed once.
	Asks func() []string
	// Color forces styling on or off; nil styles only when the writer is a
	// terminal and NO_COLOR is unset.
	Color *bool
	// Width reads the terminal width for each line; nil asks the terminal,
	// falling back to 80 columns for files. An explicit zero disables wrapping.
	Width func() int
}

// tailAnswer is how much of clean.log stands in for a missing answer.
const tailAnswer = 6000

// View appends settled entries to scrollback and replaces only the live tail.
func View(ctx context.Context, rf *runstore.RunFolder, w io.Writer, opts ViewOptions) error {
	if opts.Poll <= 0 {
		opts.Poll = 400 * time.Millisecond
	}
	v := viewer{rf: rf, w: w}
	v.colour, v.width = styleMode(w, opts)
	size := terminalSize(w)
	defer v.clearTail()
	for {
		info, err := rf.ReadForView()
		if err != nil {
			return err
		}
		now := time.Now()
		if err := v.refresh(info.Finished, now); err != nil {
			return err
		}
		v.cols = v.width()

		var asks []string
		if opts.Asks != nil {
			asks = opts.Asks()
		}
		if size != nil {
			cols, rows := size()
			v.rows = rows
			if opts.Width == nil {
				v.cols = cols
			} else if v.cols <= 0 {
				v.rows = 0
			}
		}
		if err := v.appendOutput(info, now, asks); err != nil {
			return err
		}
		if info.Finished {
			return nil
		}
		select {
		case <-ctx.Done():
			v.cancelTail(now)
			return ctx.Err()
		case <-time.After(opts.Poll):
		}
	}
}

func (v *viewer) refresh(final bool, now time.Time) error {
	if v.harness == "" {
		v.job(v.rf)
	}
	if !v.headerSent {
		now = time.Time{}
	}
	v.read(v.rf, final, now)
	return v.readErr
}

type viewer struct {
	lastMessage string
	paneReader
	rf                       *runstore.RunFolder
	w                        io.Writer
	width                    func() int
	colour, headerSent       bool
	rows                     int
	tail                     string
	hasBody, lastStep, blank bool
	cols                     int
	ask                      string
	sty                      lineStyle
}

func terminalSize(w io.Writer) func() (int, int) {
	if p, ok := w.(interface{ paneSize() (int, int) }); ok {
		return p.paneSize
	}
	f, ok := w.(*os.File)
	if !ok || !term.IsTerminal(f.Fd()) {
		return nil
	}
	return func() (int, int) {
		cols, rows, err := term.GetSize(f.Fd())
		if err != nil || cols < 1 || rows < 1 {
			return 80, 24
		}
		return cols, rows
	}
}

func pendingText(asks []string) string {
	var b strings.Builder
	for _, a := range asks {
		fmt.Fprintln(&b, "[pending]", stripControls(a))
	}
	return b.String()
}

func (v *viewer) appendOutput(info runstore.RunInfo, now time.Time, asks []string) error {
	if info.Finished {
		v.interrupt()
	}
	if !v.headerSent {
		if _, err := fmt.Fprintln(v.w, v.header(info)); err != nil {
			return err
		}
		v.headerSent = true
	}
	answer := ""
	if info.Finished {
		last, _, err := v.rf.ReadFrom(runstore.FileLastMD, 0)
		v.checkRead(runstore.FileLastMD, err)
		if v.readErr != nil {
			return v.readErr
		}
		answer = trimSpace(stripControls(v.withoutStatus(string(last))))
	}
	end := v.settled(info.Finished)
	body := v.body(v.entries[v.sent:end], now, v.answerBody(answer))
	v.sent = end
	pending := pendingText(asks)
	if v.rows > 0 && !info.Finished {
		return v.drawTail(info, now, body, pending)
	}
	v.clearTail()
	if pending != v.ask {
		v.ask = pending
		body += pending
	}
	if _, err := io.WriteString(v.w, body); err != nil {
		return err
	}
	if info.Finished {
		return v.finish(info, answer)
	}
	return nil
}

// A ccx run without an answer leaves only its quoted status, which becomes a row.
func (v *viewer) withoutStatus(last string) string {
	status, body, ok := strings.Cut(last, "\n\n")
	if v.harness != "ccx" || !ok || !strings.HasPrefix(status, "> ") || trimSpace(body) != "" {
		return last
	}
	if status = trimSpace(status[2:]); status != "" {
		v.add(paneEntry{text: status, diagnostic: true})
	}
	return ""
}

// ccx quotes its status before the answer in last.md.
func (v *viewer) answerBody(answer string) string {
	if v.harness == "ccx" && strings.HasPrefix(answer, "> ") {
		if _, body, ok := strings.Cut(answer, "\n\n"); ok {
			return trimSpace(body)
		}
	}
	return answer
}

func (v *viewer) finish(info runstore.RunInfo, answer string) error {
	v.sty.reset()
	status := Status(statusOf(info))
	if info.Start.IsZero() || info.End.IsZero() {
		status = strings.Replace(status, " in "+clock(statusOf(info).Seconds), "", 1)
	}
	fmt.Fprintln(v.w, "\n"+v.wrap(stripControls(status)+" · "+v.stepCount()+v.warningCount()))
	if answer != "" {
		if v.lastMessage == v.answerBody(answer) {
			return nil
		}
		fmt.Fprintf(v.w, "\n%s\n", v.dimmed("--- answer ---"))
		return v.printBlock(answer, true)
	}
	if v.steps > 0 || v.structured && v.plainLines() {
		_, err := fmt.Fprintln(v.w, "\nNo answer was written. See", stripControls(filepath.Join(v.rf.Dir(), runstore.FileCleanLog)))
		return err
	}
	tail, err := v.rf.Tail(runstore.FileCleanLog, tailAnswer)
	v.checkRead(runstore.FileCleanLog, err)
	if v.readErr != nil {
		return v.readErr
	}
	if log := trimSpace(stripControls(strings.Join(v.withoutShown(splitLines(tail)), "\n"))); err == nil && log != "" {
		fmt.Fprintln(v.w, "\n--- end of clean.log ---")
		return v.printBlock(log, looksMarkdown(log))
	}
	_, err = fmt.Fprintln(v.w, "\n(no answer was written)")
	return err
}

// mark is a fold's ✓ or ✗ and title; the mark is coloured when styling.
func (v *viewer) mark(sym string, st lipgloss.Style, title string) string {
	if !v.colour {
		return sym + " " + title
	}
	return st.Render(sym) + " " + title
}

// styleMode decides whether lines are styled and how the width is read.
func styleMode(w io.Writer, opts ViewOptions) (bool, func() int) {
	f, isFile := w.(*os.File)
	colour := isFile && term.IsTerminal(f.Fd()) && os.Getenv("NO_COLOR") == ""
	if opts.Color != nil {
		colour = *opts.Color
	}
	width := opts.Width
	if width == nil {
		width = func() int {
			if !isFile {
				return 80
			}
			cols, _, err := term.GetSize(f.Fd())
			if err != nil || cols < 1 {
				return 80
			}
			return cols
		}
	}
	return colour, width
}

// dimmed is a divider line, dim when styling.
func (v *viewer) dimmed(l string) string {
	if !v.colour {
		return l
	}
	return styles.dim.Render(l)
}

// Start a fresh Markdown block even when the transcript ended inside a fence.
func (v *viewer) printBlock(text string, markdown bool) error {
	if markdown {
		text = v.markdown(text, &lineStyle{})
	} else {
		text = v.wrap(text)
	}
	_, err := fmt.Fprintln(v.w, text)
	return err
}

var mdHintRe = regexp.MustCompile("(?m)^ {0,3}(#{1,6} |`{3}|~{3})|\\*\\*[^*\\n]+\\*\\*|`[^`\\n]+`")

// looksMarkdown tells Markdown from plain log text.
func looksMarkdown(s string) bool { return mdHintRe.MatchString(s) }

// c1Escapes rewrites the C1 introducers as their ESC forms, which Strip
// understands; the other C1 controls are dropped by the rune filter.
var c1Escapes = strings.NewReplacer("\u009b", "\x1b[", "\u009d", "\x1b]", "\u0090", "\x1bP",
	"\u0098", "\x1bX", "\u009e", "\x1b^", "\u009f", "\x1b_", "\u009c", "\x1b\\")

// stripControls removes escape sequences and C0/C1 control characters from
// model-controlled text, keeping tab and newline.
func stripControls(s string) string {
	s = ansi.Strip(c1Escapes.Replace(s))
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || (r >= 0x20 && r != 0x7f && (r < 0x80 || r > 0x9f)) {
			return r
		}
		return -1
	}, s)
}
