package session

import (
	"context"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

// agySurveySkip is the answer key agy's feedback survey lists last
// ("[1] Good  [2] Fine  [3] Bad  [0] Skip"). The survey takes the place of
// the input box after a turn, so no draft can sit under it.
const (
	agySurveyMark = "[0] Skip"
	agySurveySkip = "0"
)

// agySurveySettle is how long agy takes to redraw its input box after the
// survey is answered.
var agySurveySettle = 400 * time.Millisecond

// agyReadTries is how many times a read looks for the input box.
const agyReadTries = 4

// ReadWorkerInput reads a worker's input line the way its harness draws it
// (feat-5b7d42f2). An agy screen keeps the echo of each sent prompt, which
// also starts with ">", so only the framed box above the status line counts.
// When agy's feedback survey covers that box, the read skips the survey once
// and reads again.
func ReadWorkerInput(ctx context.Context, c herdr.Client, harness string, pane herdr.PaneID) Input {
	if harness != HarnessAntigravity {
		return ReadInput(ctx, c, pane)
	}
	sr, ok := c.(StyledReader)
	if !ok {
		return Input{}
	}
	// Between a turn's end and the survey agy draws neither the box nor the
	// survey for a moment, so a read with no box looks again.
	skipped := false
	for try := 0; ; try++ {
		screen, err := sr.PaneReadStyled(ctx, pane, 12)
		if err != nil {
			return Input{}
		}
		in := ParseAntigravityInput(screen)
		survey := agySurvey(screen)
		if in.Read || try == agyReadTries-1 || (survey && skipped) {
			return in
		}
		if survey {
			if err := c.SendText(ctx, pane, agySurveySkip); err != nil {
				return Input{}
			}
			skipped = true
		}
		select {
		case <-ctx.Done():
			return Input{}
		case <-time.After(agySurveySettle):
		}
	}
}

// agySurvey reports agy's feedback survey in the last lines of screen.
func agySurvey(screen string) bool {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-6; i-- {
		if text, _ := styledRunes(lines[i]); strings.Contains(string(text), agySurveyMark) {
			return true
		}
	}
	return false
}

// ParseAntigravityInput reads agy's input box: a rule, the ">" line with any
// continuation lines, and a closing rule, with at most the status line
// below. A screen without that box reads as Input{Read: false}.
func ParseAntigravityInput(screen string) Input {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	closing, below := -1, 0
	for i := len(lines) - 1; i >= 0 && closing < 0; i-- {
		switch text, _ := styledRunes(lines[i]); {
		case isRule(text):
			closing = i
		case strings.TrimSpace(string(text)) != "":
			if below++; below > 2 {
				return Input{} // output follows the last rule: no live box
			}
		}
	}
	for open := closing - 1; open >= 0; open-- {
		text, _ := styledRunes(lines[open])
		if !isRule(text) {
			continue
		}
		first, dim := styledRunes(lines[open+1])
		start := skipFrame(first, 0)
		if open+1 >= closing || !hasRunes(first, start, []rune(">")) {
			return Input{}
		}
		from := start + 1
		if from < len(first) && first[from] == ' ' {
			from++
		}
		in := Input{Read: true}
		in.add(first, dim, from)
		in.addContinuation(lines[open+2 : closing])
		return in
	}
	return Input{}
}

// isRule reports a line that is only a horizontal rule.
func isRule(text []rune) bool {
	s := strings.TrimSpace(string(text))
	return len([]rune(s)) >= 10 && strings.Trim(s, "─━") == ""
}

// agyDialogTail is how many of the screen's last lines may hold a trust
// dialog that is still open. Lines above them are scrollback.
const agyDialogTail = 12

// agyDialogOverBoundWorker names the folder-trust dialog on a bound agy
// worker's screen, or returns "". agy 1.5.20 runs its -i prompt behind that
// dialog: the hooks fire and the worker binds while the dialog still covers
// the input box, so the bind does not show that the dialog was answered
// (feat-5b7d42f2). Only the end of the screen counts, so a dialog that was
// answered and scrolled up is not reported.
func agyDialogOverBoundWorker(ctx context.Context, d Deps, pane herdr.PaneID) string {
	screen, err := d.Herdr.PaneRead(ctx, pane, screenLines)
	if err != nil {
		return ""
	}
	var tail []string
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0 && len(tail) < agyDialogTail; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			tail = append(tail, lines[i])
		}
	}
	return TrustDialog(strings.Join(tail, "\n"))
}
