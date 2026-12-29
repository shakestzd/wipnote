package runstore

import "maps"

// openCall is a tool call that started and has not ended.
type openCall struct {
	task  string // the background task id, once Claude gave one
	agent string // the subagent that started it, or ""
}

// OpenCalls are the running tool calls by tool use id. It is the one rule for
// when a call ends, for shells (session/observe.go) and for takesOver.
type OpenCalls map[string]openCall

// Take notes a tool_start and closes what a tool_end or a subagent_stop ends.
// A call with no tool use id cannot be matched to its end and is left out.
func (o OpenCalls) Take(ev Event) {
	switch ev.Kind {
	case KindToolStart:
		if ev.ToolUseID != "" {
			o[ev.ToolUseID] = openCall{agent: ev.AgentID}
		}
	case KindToolEnd:
		o.toolEnd(ev)
	case KindSubagentStop:
		o.endAgent(ev.AgentID)
	}
}

// toolEnd closes what a tool_end ends: its own call, the shell of its task
// and, when the task is a subagent, that subagent's calls. Claude also writes
// a tool_end, marked background, when a shell only went to the background:
// that one ends nothing and names the shell's task.
func (o OpenCalls) toolEnd(ev Event) {
	if ev.Background {
		if c, ok := o[ev.ToolUseID]; ok {
			c.task = ev.Task
			o[ev.ToolUseID] = c
		}
		return
	}
	delete(o, ev.ToolUseID)
	if ev.Task != "" {
		maps.DeleteFunc(o, func(_ string, c openCall) bool { return c.task == ev.Task })
		o.endAgent(ev.Task)
	}
}

// endAgent closes the calls a subagent started. Most end with it and send
// no notification then. One that lives on must not hold the worker either.
func (o OpenCalls) endAgent(agent string) {
	if agent != "" {
		maps.DeleteFunc(o, func(_ string, c openCall) bool { return c.agent == agent })
	}
}
