package usage

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/tidwall/gjson"
)

// Which project a transcript belongs to. Project.Owns is the one answer: the
// report, --this-project and the launcher's picker all ask it.

// ProjectExceptions is what the rule gets wrong. The report prints this list,
// and docs/design/fresh-start.md holds the same lines.
var ProjectExceptions = []string{
	"removing a linked worktree outside the project folder excludes its sessions",
	"a session in another project inside the project folder counts",
}

// Project is one project's checkout, to compare transcripts with. Ask ProjectOf
// for one. It remembers its answers, so it is not for concurrent use.
type Project struct {
	root    string // symlinks resolved
	folders []string
	known   map[transcriptOrigin]bool
}

// transcriptOrigin is where a transcript is filed, and where its session started.
type transcriptOrigin struct {
	folder string // its folder in the Claude Code projects folder
	cwd    string // "" when the transcript does not say
}

// ProjectOf is the project of a store owner: a checkout, or a shadow root,
// whose transcripts are filed under its checkout. It starts no process.
func ProjectOf(owner string) *Project {
	given := paths.CodeRoot(owner)
	if abs, err := filepath.Abs(given); err == nil { // a relative --project-dir
		given = abs
	}
	root := paths.EvalSymlinksBestEffort(given)
	return &Project{root: root, folders: []string{ProjectFolderName(root), ProjectFolderName(given)}, known: map[transcriptOrigin]bool{}}
}

// Owns reports whether the transcript filed in folder, of a session that
// started in cwd, belongs to p. The folder has the project's encoded prefix and
// the cwd is its root or below it. The prefix alone cannot tell /x/proj from
// /x-proj. A linked worktree of the project can be anywhere: there the cwd
// decides, because its hooks write to the store of the main checkout. Without a
// cwd a transcript cannot be placed, so it belongs to none.
func (p *Project) Owns(folder, cwd string) bool {
	cwd = strings.TrimSpace(cwd)
	if p == nil || cwd == "" {
		return false
	}
	o := transcriptOrigin{folder, cwd}
	owns, ok := p.known[o]
	if !ok {
		real := paths.EvalSymlinksBestEffort(filepath.Clean(cwd))
		owns = p.holds(real) && p.named(folder) || p.linkedAt(real)
		p.known[o] = owns
	}
	return owns
}

func (p *Project) holds(dir string) bool {
	return dir == p.root || strings.HasPrefix(dir, p.root+string(filepath.Separator))
}

// named reports whether folder can be the name of the root or a folder below it.
func (p *Project) named(folder string) bool {
	for _, name := range p.folders {
		if folder == name || strings.HasPrefix(folder, name+"-") {
			return true
		}
	}
	return false
}

// linkedAt reports whether dir is in a linked worktree of the project. Such a
// checkout keeps .git as a file, so only then git is asked for the main one.
func (p *Project) linkedAt(dir string) bool {
	for {
		info, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return !info.IsDir() && paths.EvalSymlinksBestEffort(paths.MainRepoRoot(dir)) == p.root
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// ProjectFolderName is the folder name Claude Code gives the transcripts of a
// working directory: every character other than an ASCII letter or digit
// becomes '-'. Claude does this on a JavaScript string, so a character outside
// the Basic Multilingual Plane, such as an emoji, is two units and gives two.
func ProjectFolderName(dir string) string {
	var b strings.Builder
	for _, r := range dir {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r > 0xFFFF:
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// transcriptHead is how far into a transcript its first call and its cwd are
// looked for. Early lines can be large hook attachments.
const transcriptHead = 8 << 20

var cwdMarker = []byte(`"cwd"`)

// TranscriptCwd is the folder that the session of a transcript started in: the
// first cwd in it, or "" when its head has none.
func TranscriptCwd(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var cwd string
	err = readTranscriptHead(f, func(line []byte) bool {
		if bytes.Contains(line, cwdMarker) {
			cwd = gjson.GetBytes(line, "cwd").String()
		}
		return cwd != ""
	})
	return cwd, err
}

// readTranscriptHead visits complete JSON records within the hook's byte budget.
func readTranscriptHead(f io.Reader, found func([]byte) bool) error {
	br := bufio.NewReaderSize(io.LimitReader(f, transcriptHead), 64<<10)
	for {
		line, err := br.ReadBytes('\n')
		if gjson.ValidBytes(line) && found(line) || errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// originOf reads where the transcript at path comes from. A subagent belongs
// where its session does, in whatever folder it ran; its own cwd counts only
// when the session's transcript is gone.
func originOf(root, path string, m fileMeta) (transcriptOrigin, error) {
	if m.subagent {
		cwd, err := TranscriptCwd(filepath.Join(root, m.project, m.session+".jsonl"))
		if !errors.Is(err, fs.ErrNotExist) {
			return transcriptOrigin{m.project, cwd}, err
		}
	}
	cwd, err := TranscriptCwd(path)
	return transcriptOrigin{m.project, cwd}, err
}
