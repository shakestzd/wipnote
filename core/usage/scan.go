package usage

import (
	"bufio"
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// ScanOptions say which transcripts a report reads.
type ScanOptions struct {
	Root    string    // the Claude Code projects folder (~/.claude/projects)
	Since   time.Time // calls before this are left out
	Project string    // when set, only the transcript folder with this name
}

// DefaultProjectsRoot is $CLAUDE_CONFIG_DIR/projects, or ~/.claude/projects.
func DefaultProjectsRoot() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "projects")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

// ProjectFolderName is the folder name Claude Code gives a project's
// transcripts: its absolute path with every non-alphanumeric rune as '-'.
func ProjectFolderName(projectDir string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, projectDir)
}

// Scan reads every transcript under o.Root changed since o.Since and returns
// the aggregate. Subagent transcripts count towards their parent session.
func Scan(o ScanOptions) (*Aggregate, error) {
	agg := newAggregate()
	err := filepath.WalkDir(o.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // an unreadable folder is skipped, not fatal
		}
		if d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		project, session := transcriptOwner(o.Root, path)
		if o.Project != "" && project != o.Project {
			return nil
		}
		if info, err := d.Info(); err != nil || info.ModTime().Before(o.Since) {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		agg.scanFile(f, fileMeta{project: project, session: session, subagent: IsSubagentTranscript(path)}, o.Since)
		return nil
	})
	return agg, err
}

// transcriptOwner returns the project folder and session id a transcript
// belongs to: <root>/<project>/<session>.jsonl, or
// <root>/<project>/<session>/subagents/agent-*.jsonl for a subagent.
func transcriptOwner(root, path string) (string, string) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", strings.TrimSuffix(filepath.Base(path), ".jsonl")
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	project := parts[0]
	if i := indexOf(parts, "subagents"); i > 0 {
		return project, parts[i-1]
	}
	return project, strings.TrimSuffix(parts[len(parts)-1], ".jsonl")
}

func indexOf(parts []string, s string) int {
	for i, p := range parts {
		if p == s {
			return i
		}
	}
	return -1
}

type fileMeta struct {
	project, session string
	subagent         bool
}

var toolResultMarker = []byte(`"tool_result"`)

// fileScan is the per-transcript state a scan needs: dedupe, the previous
// call (for idle-gap rebuilds) and tool names by tool_use id.
type fileScan struct {
	meta    fileMeta
	seen    map[string]bool
	prev    Call
	hasPrev bool
	oneHour bool
	tools   map[string]string
}

func (a *Aggregate) scanFile(r io.Reader, meta fileMeta, since time.Time) {
	fs := &fileScan{meta: meta, seen: map[string]bool{}, tools: map[string]string{}}
	br := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			a.scanLine(fs, line, since)
		}
		if err != nil {
			return
		}
	}
}

func (a *Aggregate) scanLine(fs *fileScan, line []byte, since time.Time) {
	if c, ok := ParseCall(line); ok {
		noteToolNames(fs, line)
		if c.ID != "" {
			if fs.seen[c.ID] {
				return
			}
			fs.seen[c.ID] = true
		}
		if !c.Time.Before(since) {
			a.addCall(fs, c)
		}
		fs.prev, fs.hasPrev = c, true
		fs.oneHour = fs.oneHour || c.Cache1h > 0
		return
	}
	if bytes.Contains(line, toolResultMarker) {
		a.addToolResults(fs, line, since)
	}
}

// noteToolNames maps each tool_use id in an assistant line to its tool name.
func noteToolNames(fs *fileScan, line []byte) {
	gjson.GetBytes(line, "message.content").ForEach(func(_, b gjson.Result) bool {
		if b.Get("type").String() == "tool_use" {
			fs.tools[b.Get("id").String()] = b.Get("name").String()
		}
		return true
	})
}

func (a *Aggregate) addToolResults(fs *fileScan, line []byte, since time.Time) {
	r := gjson.ParseBytes(line)
	if r.Get("type").String() != "user" {
		return
	}
	ts, _ := time.Parse(time.RFC3339Nano, r.Get("timestamp").String())
	if ts.Before(since) {
		return
	}
	r.Get("message.content").ForEach(func(_, b gjson.Result) bool {
		if b.Get("type").String() != "tool_result" {
			return true
		}
		name := fs.tools[b.Get("tool_use_id").String()]
		if name == "" {
			name = "unknown"
		}
		a.addToolOutput(name, resultChars(b.Get("content")), fs.meta.session, ts)
		return true
	})
}

// resultChars is the text size of a tool_result's content (a string or a
// list of blocks; non-text blocks count by their raw size).
func resultChars(c gjson.Result) int64 {
	if c.Type == gjson.String {
		return int64(len(c.String()))
	}
	var n int64
	c.ForEach(func(_, b gjson.Result) bool {
		if b.Get("type").String() == "text" {
			n += int64(len(b.Get("text").String()))
		} else {
			n += int64(len(b.Raw))
		}
		return true
	})
	return n
}
