package render

import (
	"encoding/json"

	"strings"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

type transcript struct {
	noise          cleaner
	wrapper        execPair
	warnings       map[string]string // distinct message to its clean.log text
	codexErrors    []cxItem
	warningBlock   string
	harness, model string
	entries        []paneEntry
	pending        map[string]int
	steps, sent    int
}

func (p *paneReader) job(rf *runstore.RunFolder) {
	data, _, err := rf.ReadFrom(runstore.FileJob, 0)
	p.checkRead(runstore.FileJob, err)
	var job struct {
		Kind string
		Argv []string
	}
	if json.Unmarshal(data, &job) != nil {
		return
	}
	p.harness = strings.TrimSuffix(job.Kind, "-print")
	for i, a := range job.Argv {
		if (a == "--model" || a == "-m") && i+1 < len(job.Argv) {
			p.model = job.Argv[i+1]
			break
		}
		if value, ok := strings.CutPrefix(a, "--model="); ok {
			p.model = value
			break
		}
	}
}

func (p *transcript) add(e paneEntry) {
	if e.action != "" {
		p.steps++
	}
	p.entries = append(p.entries, e)
}

func (p *transcript) start(id string, e paneEntry, now time.Time) {
	if p.pending == nil {
		p.pending = make(map[string]int)
	}
	p.pending[id] = len(p.entries)
	e.running = true
	e.started = now
	p.add(e)
}

func (p *transcript) complete(id string, e paneEntry, failed bool, output string, now time.Time) {
	recorded, unknown := e.elapsed, e.unknown
	i, found := p.pending[id]
	if found {
		e = p.entries[i]
		delete(p.pending, id)
		e.running = false
		e.unknown = unknown
		if recorded > 0 {
			e.elapsed = recorded
		} else if !e.started.IsZero() {
			e.elapsed = now.Sub(e.started)
		}
	}
	if failed {
		e.failure = failureTail(output)
	} else if !found || i >= p.sent {
		e.groupTool()
	}
	if found {
		p.finish(i, e)
	} else {
		p.add(e)
	}
}

// finish gives a started step its outcome. A start that is already in
// scrollback is repeated, without counting a second step.
func (p *transcript) finish(i int, e paneEntry) {
	if i < p.sent {
		p.entries = append(p.entries, e)
	} else {
		p.entries[i] = e
	}
}

func (e *paneEntry) groupTool() {
	switch e.action {
	case "Read":
		e.targets = []string{e.text}
	case "Grep", "Glob":
		e.action = "Search"
		e.queries = []string{e.text}
	}
}

func (p *transcript) plainLines() bool {
	return p.harness == "antigravity" || p.harness == "codex-review"
}

func (p *transcript) addPlain(line string) {
	if p.harness == "codex-review" {
		p.noise.review = true
		kept, ok := p.noise.line(validText(line))
		if !ok {
			return
		}
		line = kept
	}
	p.add(paneEntry{text: line})
}

const damagedEvent = "raw.log holds an incomplete event"

// damaged reports a cut-off event. Its text can hold private tool input.
func damaged(line string) bool {
	_, ok := parseObj(line)
	return !ok && strings.HasPrefix(line, `{"`)
}

func (p *transcript) raw(line string, now time.Time) {
	if p.plainLines() {
		p.addPlain(line)
		return
	}
	o, ok := parseObj(line)
	if !ok && damaged(line) {
		p.flushWarning()
		p.add(paneEntry{text: damagedEvent, diagnostic: true})
		return
	}
	if !ok {
		p.stderr(line)
		return
	}
	p.flushWarning()
	if p.wrapper.duplicate(o) {
		return
	}
	if item, ok := codexEvent(o); ok {
		if p.harness == "" {
			p.harness = "codex"
		}
		p.codex(o.sub("item"), item, now)
		return
	}
	if typ, _ := str(o["type"]); typ == "system" {
		if model, ok := str(o["model"]); ok {
			p.model = model
		}
	}
	for _, it := range claudeEvents(o) {
		if p.harness == "" {
			p.harness = "claude"
		}
		switch it.k {
		case "say":
			p.add(paneEntry{text: it.text})
		case "call":
			action := it.name
			if action == "Bash" {
				action = "$"
			}
			e := paneEntry{action: action, text: it.arg}
			if it.wholeInput {
				e.text = "" // it can hold private values
			}
			p.start(it.id, e, now)
		case "result":
			p.complete(it.id, paneEntry{action: "Result", unknown: !it.err}, it.err, it.text, now)
		}
	}
}

func (p *transcript) codex(item obj, it cxItem, now time.Time) {
	id := idOf(item["id"])
	switch it.k {
	case "say", "think":
		p.add(paneEntry{text: it.text, thinking: it.k == "think"})
	case "err":
		if severity, _ := str(item["severity"]); severity == "warning" {
			line, _ := codexTxt(it)
			p.warn(it.text, line)
		} else {
			p.codexErrors = append(p.codexErrors, it)
			p.add(paneEntry{text: "✗ " + it.pre + it.text, diagnostic: true})
		}
	case "call":
		e := paneEntry{action: it.name}
		server, _ := str(item["server"])
		tool, _ := str(item["tool"])
		e.text = strings.TrimSpace(server + " " + tool)
		if e.text == "" && it.arg != nil && it.name != "tool_call" && it.name != "collab_tool_call" {
			e.text = *it.arg
		}
		if it.bare {
			e.action = "$"
			e.text = unwrapCommand(e.text, paneWrapper)
			p.start(id, e, now)
		} else {
			if status, _ := str(item["status"]); status == "failed" {
				e.failure = "the tool reported a failure"
			}
			e.unknown = e.failure == ""
			p.add(e)
		}
	case "result":
		e := paneEntry{action: "$"}
		if ms := numOf(item["duration_ms"]); ms > 0 {
			e.elapsed = time.Duration(ms * float64(time.Millisecond))
		}
		if it.command != nil {
			e.text = unwrapCommand(*it.command, paneWrapper)
		}
		status, _ := str(item["status"])
		failed := it.err || status == "failed"
		e.unknown = !failed && it.code == "?"
		p.complete(id, e, failed, it.text, now)
	}
}

func failureTail(output string) string {
	s := strings.TrimSpace(stripControls(output))
	if s == "" {
		return "command failed"
	}
	end := len(s)
	for range 8 {
		end = strings.LastIndexByte(s[:end], '\n')
		if end < 0 {
			return s
		}
	}
	return strings.Clone(s[end+1:])
}

// Codex wraps an exec command in a separate tool_call with its own ID.
// Suppress only the closing event of an observed matching pair.
type execPair struct {
	tool, command string
	completed     bool
}

func (pair *execPair) duplicate(o obj) bool {
	event, _ := str(o["type"])
	if event != "item.started" && event != "item.completed" {
		return false
	}
	item := o.sub("item")
	id := idOf(item["id"])
	kind, _ := str(item["type"])
	if kind == "tool_call" {
		tool, _ := str(item["tool"])
		bare := id != "" && tool == "exec" && len(item) == 3
		if event == "item.started" && bare {
			*pair = execPair{tool: id}
			return false
		}
		match := bare && pair.tool == id && pair.completed
		*pair = execPair{}
		return match
	}
	if kind == "command_execution" && pair.tool != "" && id != "" {
		if event == "item.started" {
			pair.command = id
		} else {
			pair.completed = pair.command == id
		}
	}
	return false
}

func (p *transcript) warn(message, log string) {
	if p.warnings == nil {
		p.warnings = make(map[string]string)
	}
	p.warnings[message] = log
}

func (p *transcript) stderr(line string) {
	codex := p.harness == "" || p.harness == "codex"
	p.noise.review = codex
	if p.warningBlock != "" && warningContinuation(line) {
		p.warningBlock += "\n" + line
		return
	}
	p.flushWarning()
	if codex && strings.HasPrefix(line, "WARNING:") {
		p.warningBlock = line
		return
	}
	if kept, ok := p.noise.line(validText(line)); ok {
		if text, _ := diagnosticText(kept); text != "" {
			p.add(paneEntry{text: text, diagnostic: true})
		}
	}
}

func (p *transcript) flushWarning() {
	if p.warningBlock != "" {
		p.warn(p.warningBlock, p.warningBlock)
		p.warningBlock = ""
	}
}

func warningContinuation(line string) bool {
	text := strings.TrimLeft(line, " \t")
	if text == "" || strings.HasPrefix(text, "ERROR") {
		return false
	}
	return text != line || strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "• ")
}
