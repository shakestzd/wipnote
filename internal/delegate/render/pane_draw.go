package render

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func fit(s string, width int) string {
	if width <= 0 {
		return s
	}
	return ansi.Truncate(s, width, "…")
}

func (v *viewer) row(left, right string) string {
	if right == "" {
		return fit(left, v.cols)
	}
	if v.cols <= 0 {
		return left + "  " + right
	}
	space := v.cols - ansi.StringWidth(right) - 2
	if space < 4 {
		return fit(left, v.cols)
	}
	left = fit(left, space)
	return left + strings.Repeat(" ", v.cols-ansi.StringWidth(left)-ansi.StringWidth(right)) + right
}

func (v *viewer) header(info runstore.RunInfo) string {
	label := collapse(stripControls(info.Label))
	if label == "" {
		label = "Delegation run"
	}
	state := v.mark("●", styles.ok, "running")
	if info.Finished {
		state = v.mark("●", styles.ok, "finished")
		if info.Exit != 0 {
			state = v.mark("●", styles.fail, "failed")
		}
	}
	var parts []string
	for _, s := range []string{v.harness, v.model} {
		if s != "" {
			parts = append(parts, collapse(stripControls(s)))
		}
	}
	if !info.Finished && v.rows > 0 {
		return fit(label, v.cols) + "\n" + v.dimmed(fit(strings.Join(parts, " · "), v.cols)) + "\n" + v.dimmed(strings.Repeat("─", v.cols))
	}
	parts = append(parts, v.stepCount())
	if !info.Start.IsZero() && (!info.Finished || !info.End.IsZero()) {
		parts = append(parts, clock(statusOf(info).Seconds))
	}
	return v.row(label, state) + "\n" + v.dimmed(fit(strings.Join(parts, " · "), v.cols)) + "\n" + v.dimmed(strings.Repeat("─", max(0, v.cols)))
}

func (v *viewer) drawStep(e paneEntry, now time.Time) string {
	title, detail := e.summary()
	detail = collapse(stripControls(detail))
	mark := v.mark("✓", styles.ok, title)
	if e.running {
		mark = v.mark("◐", styles.ok, title)
		if !e.started.IsZero() {
			e.elapsed = now.Sub(e.started)
		}
	} else if e.failure != "" {
		mark = v.mark("✗", styles.fail, title)
	} else if e.unknown {
		mark = v.dimmed("•") + " " + title
	}
	right := v.stepDetail(mark, detail, e)
	width := v.cols
	if right != "" {
		width -= ansi.StringWidth(right) + 2
	}
	overflow := v.cols > 0 && ansi.StringWidth(mark) > width
	line := v.row(mark, right)
	if overflow && e.action == "$" {
		line = v.wrapCommand(mark, right)
	}
	if e.failure != "" {
		for _, l := range strings.Split(e.failure, "\n") {
			line += "\n" + v.dimmed(fit("    "+expandTabs(l), v.cols))
		}
	}
	return line
}

func (v *viewer) wrapCommand(mark, right string) string {
	lines := strings.Split(ansi.Hardwrap(mark, v.cols, true), "\n")
	if len(lines) > 3 {
		omitted := runeLen(ansi.Strip(strings.Join(lines[2:], "")))
		note := fmt.Sprintf("… %d more characters", omitted)
		lines = append(lines[:2], v.dimmed(fit(note, v.cols)))
	}
	if right != "" {
		if len(lines) < 3 {
			lines = append(lines, right)
		} else if ansi.StringWidth(lines[2])+ansi.StringWidth(right)+2 <= v.cols {
			lines[2] = v.row(lines[2], right)
		}
	}
	return strings.Join(lines, "\n")
}

func (v *viewer) stepDetail(mark, detail string, e paneEntry) string {
	duration := ""
	if e.elapsed > 0 || e.running && !e.started.IsZero() {
		duration = strings.TrimSuffix(fmt.Sprintf("%.1f", e.elapsed.Seconds()), ".0") + "s"
	}
	if detail != "" && v.cols > 0 {
		room := v.cols - ansi.StringWidth(mark) - len(duration) - 4
		if room > 0 {
			detail = fit(detail, room)
		} else {
			detail = ""
		}
	}
	if detail != "" && duration != "" {
		detail += "  "
	}
	if detail+duration == "" {
		return ""
	}
	return v.dimmed(detail + duration)
}

func (v *viewer) body(entries []paneEntry, now time.Time, answer string) string {
	var b strings.Builder
	for _, e := range groupSteps(entries) {
		step := e.action != ""
		if !step {
			e.text = stripControls(e.text)
		}
		if !step && !e.thinking && !e.diagnostic && e.text != "" {
			message := trimSpace(e.text)
			if answer != "" && message == answer {
				continue
			}
			v.lastMessage = message
		}
		if !step && e.text == "" {
			v.blank = true
			continue
		}
		if v.hasBody && (step != v.lastStep || !step && v.blank) {
			b.WriteByte('\n')
		}
		if step {
			b.WriteString(v.drawStep(e, now))
			v.sty.reset()
		} else if e.thinking {
			b.WriteString(v.dimmed(ansi.Wrap(e.text, v.cols, "")))
		} else {
			b.WriteString(v.markdown(e.text, &v.sty))
		}
		b.WriteByte('\n')
		v.hasBody, v.lastStep, v.blank = true, step, false
	}
	return b.String()
}

func (v *viewer) stepCount() string {
	if v.steps == 1 {
		return "1 step"
	}
	return fmt.Sprintf("%d steps", v.steps)
}

func (v *viewer) wrap(s string) string {
	if v.cols > 0 {
		return ansi.Wrap(s, v.cols, "")
	}
	return s
}

func (v *viewer) warningCount() string {
	n := len(v.warnings)
	if _, seen := v.warnings[v.warningBlock]; v.warningBlock != "" && !seen {
		n++
	}
	if n == 0 {
		return ""
	}
	label := fmt.Sprintf("%d warnings in raw.log", n)
	if n == 1 {
		label = "1 warning in raw.log"
	}
	return " · " + v.dimmed(label)
}
