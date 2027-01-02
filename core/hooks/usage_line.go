package hooks

import (
	"strings"

	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/tidwall/gjson"
)

// lineKind is what one transcript line means for the turns in it.
type lineKind string

const (
	// lineNone is no part of the conversation: a subagent's line, or one of the
	// many types Claude Code writes for itself. Some of those repeat a message
	// with its role, so only the type of the line counts.
	lineNone lineKind = "none"
	// linePrompt opens a turn that a person asked for, also through a mod.
	linePrompt lineKind = "prompt"
	// lineReport opens a turn that Claude Code started itself.
	lineReport lineKind = "report"
	// lineInside belongs to the turn around it, or to none: a tool's result, a
	// reminder, or a local command, which the model does not answer.
	lineInside lineKind = "inside"
	// lineStopped says that the person interrupted the turn.
	lineStopped lineKind = "stopped"
	lineFailed  lineKind = "failed"
	// lineAnswer came from the model.
	lineAnswer lineKind = "answer"
)

// localTags start the lines of a local command and of what a command printed.
// A skill is a prompt: its line starts with its message, not with its name.
var localTags = []string{"<command-name>", "<local-command-", "<bash-stdout>", "<bash-stderr>"}

// classifyLine is the one rule for which transcript lines count, and as what.
// A report or a prompt that arrives while a turn runs is an attachment in that
// turn and not a user line, so it opens none.
func classifyLine(l gjson.Result) lineKind {
	kind := l.Get("type").String()
	switch {
	case l.Get("isSidechain").Bool() || kind != "user" && kind != "assistant":
		return lineNone
	case kind == "assistant":
		if l.Get("isApiErrorMessage").Bool() || l.Get("message.model").String() == "<synthetic>" {
			return lineFailed
		}
		return lineAnswer
	}
	text := lineText(l)
	switch {
	case text == "" || l.Get("isMeta").Bool() || l.Get("isCompactSummary").Bool() || hasLocalTag(text):
		return lineInside
	case strings.HasPrefix(text, "[Request interrupted"):
		return lineStopped
	case l.Get("origin.kind").String() == "task-notification" || ingest.IsSystemMessage(text):
		return lineReport
	}
	return linePrompt
}

func hasLocalTag(text string) bool {
	for _, tag := range localTags {
		if strings.HasPrefix(text, tag) {
			return true
		}
	}
	return false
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
