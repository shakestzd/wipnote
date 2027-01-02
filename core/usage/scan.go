package usage

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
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

// ProjectFolder is the transcript folder of the project that owns a store.
// Transcripts are filed under the checkout, not under an app-owned store.
func ProjectFolder(storeDir string) string {
	return ProjectFolderName(paths.CodeRoot(filepath.Dir(storeDir)))
}

// Scan reads every transcript under o.Root changed since o.Since and returns
// the aggregate. Subagent transcripts count towards their parent session.
func Scan(o ScanOptions) (*Aggregate, error) {
	agg := newAggregate()
	err := filepath.WalkDir(o.Root, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // no transcripts yet, or one that was just deleted
		}
		if err != nil {
			agg.skip(path, err) // the other folders still count
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		project, session := transcriptOwner(o.Root, path)
		if o.Project != "" && project != o.Project {
			return nil
		}
		info, err := d.Info()
		if err == nil && info.ModTime().Before(o.Since) {
			return nil
		}
		if err == nil {
			err = agg.scanPath(path, fileMeta{project: project, session: session, subagent: IsSubagentTranscript(path)}, o.Since)
		}
		if err != nil {
			agg.skip(path, err)
		}
		return nil
	})
	return agg, err
}

// skip records a file or folder, or the rest of one, that the report leaves out.
func (a *Aggregate) skip(path string, err error) {
	a.unreadable = append(a.unreadable, Unreadable{Path: path, Error: err.Error()})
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

var errNotJSON = errors.New("not a whole JSON record")

func (a *Aggregate) scanPath(path string, meta fileMeta, since time.Time) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fs := &fileScan{meta: meta, seen: map[string]bool{}, tools: map[string]string{}}
	bad := Unreadable{Path: path}
	err = eachLine(f, func(n int, line []byte) {
		switch {
		case len(bytes.TrimSpace(line)) == 0:
		case !gjson.ValidBytes(line):
			bad.noteLine(n, errNotJSON)
		default:
			a.scanLine(fs, line, since)
		}
	})
	if bad.Lines > 0 {
		a.unreadable = append(a.unreadable, bad)
	}
	return err
}

func (a *Aggregate) scanLine(fs *fileScan, line []byte, since time.Time) {
	if c, ok := ParseCall(line); ok {
		files := noteToolUses(fs, line)
		again := c.ID != "" && fs.seen[c.ID]
		own := isOwnCall(c, fs.meta.subagent)
		if own {
			a.head(fs.meta).add(c, again, files)
		}
		if again {
			return
		}
		fs.seen[c.ID] = true
		if !c.Time.Before(since) {
			a.addCall(fs, c)
			if own {
				a.ownCalls = append(a.ownCalls, sessionCall{fs.meta.project, fs.meta.session, c.Time, c.Units()})
			}
		}
		fs.prev, fs.hasPrev = c, true
		fs.oneHour = fs.oneHour || c.Cache1h > 0
		return
	}
	if bytes.Contains(line, toolResultMarker) {
		a.addToolResults(fs, line, since)
	}
}

// noteToolUses maps each tool_use id in an assistant line to its tool name,
// and returns the files its new Read calls name.
func noteToolUses(fs *fileScan, line []byte) []string {
	var files []string
	gjson.GetBytes(line, "message.content").ForEach(func(_, b gjson.Result) bool {
		if b.Get("type").String() != "tool_use" {
			return true
		}
		id, name := b.Get("id").String(), b.Get("name").String()
		if _, known := fs.tools[id]; !known && name == "Read" {
			files = append(files, filepath.Clean(b.Get("input.file_path").String()))
		}
		fs.tools[id] = name
		return true
	})
	return files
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
		size := measureResult(b.Get("content"))
		if size.images > 0 {
			a.addImages(name, size.images, size.encoded)
		}
		if size.other {
			a.addToolOutput(name, size.chars, fs.meta.session, ts)
		}
		return true
	})
}

// resultSize is what one tool_result holds: text, and images apart from it.
// other is false when the result is nothing but images.
type resultSize struct {
	chars, encoded int64
	images         int
	other          bool
}

// measureResult sizes a tool_result's content, a string or a list of blocks.
// A block that is neither text nor an image counts by its raw size.
func measureResult(c gjson.Result) resultSize {
	if c.Type == gjson.String {
		return resultSize{chars: int64(len(c.String())), other: true}
	}
	var s resultSize
	c.ForEach(func(_, b gjson.Result) bool {
		switch b.Get("type").String() {
		case "image":
			s.images++
			s.encoded += int64(len(b.Get("source.data").String()))
			return true
		case "text":
			s.chars += int64(len(b.Get("text").String()))
		default:
			s.chars += int64(len(b.Raw))
		}
		s.other = true
		return true
	})
	s.other = s.other || s.images == 0
	return s
}
