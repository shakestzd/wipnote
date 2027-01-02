package usage

import (
	"fmt"
	"strconv"
)

// HandoffLevel returns the highest handoff threshold ctx has reached, as its
// index in thresholds, or -1 below the first.
func HandoffLevel(ctx int64, thresholds []int) int {
	level := -1
	for i, t := range thresholds {
		if t > 0 && ctx >= int64(t) {
			level = i
		}
	}
	return level
}

// HandoffKey is the once-per-session key for a handoff threshold.
func HandoffKey(threshold int) string { return "usage-handoff-" + strconv.Itoa(threshold) }

// HandoffBlockKey limits retries independently of the saved handoff.
func HandoffBlockKey(threshold int) string { return HandoffKey(threshold) + "-block" }

func switchHint(mode FreshMode) string {
	if mode == FreshAuto {
		return "The terminal mod can switch automatically. Otherwise type /clear when prompted."
	}
	return "Type /clear to switch after wipnote holds your prompt."
}

// HandoffMessage is the user-facing note after a handoff was written. The
// first threshold says what to do; later ones add the cost of not doing it.
func HandoffMessage(level int, ctx int64, path string, mode FreshMode) string {
	msg := fmt.Sprintf("wipnote: context is %s tokens. Handoff saved to %s. %s Run wipnote usage keep to stay here. Set usage.fresh_start to off to disable threshold switches.",
		HumanTokens(float64(ctx)), path, switchHint(mode))
	if level > 0 {
		msg += fmt.Sprintf(" Each call now costs at least ~%s units.", HumanTokens(WarmCallUnits(ctx)))
	}
	return msg
}

// ColdResumeMessage compares resuming a cold session with starting fresh
// from the handoff.
func ColdResumeMessage(ctx int64, oneHour bool, freshTokens int, handoffPath string) string {
	msg := fmt.Sprintf("wipnote: the prompt cache has expired. Resuming rewrites %s tokens (~%s units). A fresh session with the handoff costs ~%s.",
		HumanTokens(float64(ctx)), HumanTokens(RewriteUnits(ctx, oneHour)), HumanTokens(RewriteUnits(int64(freshTokens), false)))
	if handoffPath != "" {
		msg += " Handoff: " + handoffPath + "."
	}
	return msg + " (switch off: usage.cold_resume=false)"
}

// ColdBlockMessage is the reason shown when the first prompt to a cold
// session is held. promptPath is where the held prompt was saved.
func ColdBlockMessage(ctx int64, oneHour bool, freshTokens int, handoffPath, promptPath string) string {
	msg := fmt.Sprintf("wipnote held this prompt: the prompt cache has expired, so sending it rewrites %s tokens (~%s units). A fresh session with the handoff costs ~%s.",
		HumanTokens(float64(ctx)), HumanTokens(RewriteUnits(ctx, oneHour)), HumanTokens(RewriteUnits(int64(freshTokens), false)))
	msg += " Press Fresh start in the orchestra band or type /clear: the new session picks up the handoff"
	if handoffPath != "" {
		msg += " (" + handoffPath + ")"
	}
	msg += "."
	if promptPath != "" {
		msg += " Your prompt is saved at " + promptPath + " and Fresh start gives it to the new session."
	}
	return msg + " Send it again to resume here anyway. (switch off: usage.cold_resume_block=false)"
}

// DelegateHint is the two lines SessionStart adds once per session.
const DelegateHint = "Context is re-sent on every call, so keep it small: send exploration, log reading and browser QA to a subagent and bring back only a summary.\n" +
	"Bound noisy commands yourself (`| tail -50`, `-n`, offset/limit on Read); wipnote may clip the rest to a file you can read."
