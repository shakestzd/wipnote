package render

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

type logCursor struct{ offset, size int64 }

type paneReader struct {
	transcript
	structured             bool
	readErr                error
	rawCursor, cleanCursor logCursor
	doc                    docReader
	cleanBody              bool
	notes                  []string
}

func (r *paneReader) read(rf *runstore.RunFolder, final bool, now time.Time) {
	data := r.readLines(rf, runstore.FileRawLog, &r.rawCursor, final)
	if r.harness == "ccx" {
		r.readFallback(r.readLines(rf, runstore.FileCleanMD, &r.cleanCursor, final), final)
		for _, line := range data {
			r.stderr(line)
		}
		return
	}
	var body []string
	if final && !r.structured {
		r.cleanCursor = logCursor{}
		r.cleanBody = false
	}
	if !r.cleanBody {
		body = r.readNotes(r.readLines(rf, runstore.FileCleanMD, &r.cleanCursor, final))
	}
	for _, line := range data {
		before := len(r.entries)
		r.raw(line, now)
		if len(r.entries) > before && !r.entries[before].diagnostic {
			r.structured = true
		}
	}
	if !final {
		return
	}
	r.flushWarning()
	switch r.source() {
	case runstore.FileRawLog:
		return
	case runstore.FileCleanMD:
		r.readFallback(r.withoutShown(body), true)
		return
	}
	// Without an answer the viewer ends with this log, so do not print it here too.
	if last, _, err := rf.ReadFrom(runstore.FileLastMD, 0); err != nil || trimSpace(string(last)) == "" {
		return
	}
	log := r.readLines(rf, runstore.FileCleanLog, &logCursor{}, true)
	for _, line := range r.withoutShown(log) {
		r.add(paneEntry{text: line})
	}
}

func (r *paneReader) readFallback(lines []string, final bool) {
	var prose []string
	flush := func() {
		if len(prose) > 0 {
			r.add(paneEntry{text: strings.Trim(strings.Join(prose, "\n"), "\n")})
			prose = nil
		}
	}
	for _, line := range lines {
		switch kind, part := r.doc.line(line); kind {
		case lineProse:
			if r.harness == "ccx" && r.doc.fence == nil && ccxUsage.MatchString(line) {
				flush()
				r.add(paneEntry{text: line, diagnostic: true})
				continue
			}
			if r.doc.fence == nil && (line == "### Assistant" || line == "### Turn") {
				continue
			}
			prose = append(prose, line)
		case lineFoldEnd:
			flush()
			r.fold(part)
		}
	}
	flush()
	if final {
		if part, ok := r.doc.flush(); ok {
			r.fold(part)
		}
	}
}

// The runner writes startup notes directly to both cleaned files.
// Read just the Markdown preamble. Raw events and stderr own the rest.
func (r *paneReader) readNotes(lines []string) []string {
	for i, line := range lines {
		if line == "" {
			continue
		}
		if line == mcpNote || !strings.HasPrefix(line, "*") || strings.HasPrefix(line, "**") || !strings.HasSuffix(line, "*") {
			r.cleanBody = true
			return lines[i:]
		}
		if !slices.Contains(r.notes, line) {
			r.notes = append(r.notes, line)
			r.add(paneEntry{text: line, diagnostic: true})
		}
	}
	return nil
}

func (r *paneReader) checkRead(name string, err error) {
	if err != nil && !errors.Is(err, os.ErrNotExist) && r.readErr == nil {
		r.readErr = fmt.Errorf("read %s: %w", name, err)
	}
}

func (p *transcript) interrupt() {
	for _, i := range slices.Sorted(maps.Values(p.pending)) {
		e := p.entries[i]
		e.running = false
		e.unknown = true
		p.finish(i, e)
	}
	p.pending = nil
}

func (r *paneReader) readLines(rf *runstore.RunFolder, name string, cursor *logCursor, final bool) []string {
	data, size, err := rf.ReadFrom(name, cursor.offset)
	if err != nil {
		r.checkRead(name, err)
		return nil
	}
	if size < cursor.size {
		if name == runstore.FileRawLog {
			r.flushWarning()
			r.interrupt()
			r.wrapper = execPair{}
			r.noise = cleaner{}
		} else {
			r.doc = docReader{}
			r.cleanBody = false
		}

		cursor.offset = 0
		data, size, err = rf.ReadFrom(name, 0)
		r.checkRead(name, err)
	}
	cursor.size = size
	if !final {
		data = data[:bytes.LastIndexByte(data, '\n')+1]
	}
	cursor.offset += int64(len(data))
	return splitLines(data)
}

var (
	ccxUsage    = regexp.MustCompile(`^\*.+ in [0-9]+s, [0-9]+ turns, [0-9]+ in / [0-9]+ out tokens.*\*$`)
	fenceLineRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	headLineRe  = regexp.MustCompile(`^#{1,6} `)
)

func (r *paneReader) fold(p Part) {
	title, exit := splitResultTitle(p.Title, r.harness == "codex" || r.harness == "")
	action, target, _ := strings.Cut(title, ": ")
	if action == "Bash" {
		action = "$"
	}
	e := paneEntry{action: action, text: target, unknown: exit == "" || exit == "?"}
	if p.Failed || !e.unknown && exit != "0" {
		var lines []string
		for _, l := range strings.Split(p.Body, "\n") {
			if trimSpace(l) == "" || fenceLineRe.MatchString(l) || headLineRe.MatchString(l) || strings.HasPrefix(l, "> **error**") || labelRe.MatchString(l) {
				continue
			}
			lines = append(lines, l)
		}
		e.failure = failureTail(strings.Join(lines, "\n"))
	} else {
		e.groupTool()
	}
	r.add(e)
}

// Cleaned logs repeat the diagnostics on screen and the warnings in the status.
func (p *transcript) withoutShown(lines []string) []string {
	skip := make(map[string]bool)
	for _, e := range p.entries {
		if e.diagnostic {
			skip[e.text], skip[errquote(e.text)] = true, true
		}
	}
	for _, item := range p.codexErrors {
		log, _ := codexTxt(item)
		md, _ := codexMD(item)
		skip[log], skip[strings.TrimSuffix(md, "\n")] = true, true
	}
	for message, block := range p.warnings {
		skip[errquote(message)] = true
		for _, line := range strings.Split(block, "\n") {
			skip[line] = true
		}
	}
	var kept []string
	for _, line := range lines {
		if skip[line] || damaged(line) {
			continue
		}
		if n := len(kept); line == "```" && n > 0 && kept[n-1] == "```text" {
			kept = kept[:n-1] // the block held only what is on screen
			continue
		}
		kept = append(kept, line)
	}
	return kept
}

func (r *paneReader) source() string {
	if r.structured {
		return runstore.FileRawLog
	}
	if r.harness == "ccx" || r.cleanCursor.size > 0 {
		return runstore.FileCleanMD
	}
	return runstore.FileCleanLog
}
