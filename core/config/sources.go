package config

import (
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// source is a place where the harness reads settings: one file, a folder tree
// of files with one extension, or a folder of skills. The table below is the
// only list of them, with the settings files named by claudesettings. list, save,
// create and the history names follow it.
type source struct {
	scope, path, kind, writer string

	tree, skills bool   // path is a folder
	ext          string // with tree: the files that count, "" for all
	creatable    bool   // config create may add a file here
}

const (
	importKind = "import"
	hookKind   = "hook"
)

var sources = []source{
	{scope: userScope, path: claudesettings.File, kind: "settings", writer: "person, /config, /plugin, config-doctor"},
	{scope: userScope, path: claudesettings.LocalFile, kind: "settings", writer: "Claude Code"},
	{scope: userScope, path: memoryFile, kind: "instructions", writer: "person"},
	{scope: userScope, path: stateFile, kind: "state", writer: "Claude Code, claude mcp add"},
	{scope: userScope, path: ".claude/plugins/installed_plugins.json", kind: "plugins", writer: "claude plugin install"},
	{scope: userScope, path: ".claude/plugins/known_marketplaces.json", kind: "marketplaces", writer: "claude plugin marketplace add"},
	{scope: userScope, path: ".claude/agents", kind: "agent", writer: "person", tree: true, ext: ".md", creatable: true},
	{scope: userScope, path: ".claude/commands", kind: "command", writer: "person", tree: true, ext: ".md", creatable: true},
	{scope: userScope, path: ".claude/hooks", kind: hookKind, writer: "person", tree: true},
	{scope: userScope, path: ".claude/skills", kind: "skill", writer: "person and installers", skills: true, creatable: true},
	{scope: userScope, path: ".claude/rules", kind: "rule", writer: "person", tree: true, ext: ".md", creatable: true},
	{scope: projectScope, path: claudesettings.File, kind: "settings", writer: "team"},
	{scope: projectScope, path: claudesettings.LocalFile, kind: "settings", writer: "Claude Code"},
	{scope: projectScope, path: ".mcp.json", kind: "mcp", writer: "team"},
	{scope: projectScope, path: "CLAUDE.md", kind: "instructions", writer: "team"},
	{scope: projectScope, path: memoryFile, kind: "instructions", writer: "team"},
	{scope: projectScope, path: "CLAUDE.local.md", kind: "instructions", writer: "person"},
	{scope: projectScope, path: "AGENTS.md", kind: "instructions", writer: "team"},
	{scope: projectScope, path: ".claude/rules", kind: "rule", writer: "team", tree: true, ext: ".md", creatable: true},
	{scope: projectScope, path: ".claude/agents", kind: "agent", writer: "team", tree: true, ext: ".md", creatable: true},
	{scope: projectScope, path: ".claude/commands", kind: "command", writer: "team", tree: true, ext: ".md", creatable: true},
	{scope: projectScope, path: ".claude/hooks", kind: hookKind, writer: "team", tree: true},
	{scope: projectScope, path: ".claude/skills", kind: "skill", writer: "team", skills: true, creatable: true},
}

const (
	memoryFile = ".claude/CLAUDE.md"
	stateFile  = ".claude.json"
	skillFile  = "SKILL.md"
)

// importSource is for the files that the user's instructions name with @path.
var importSource = source{scope: userScope, kind: importKind, writer: "person"}

func sourceFor(scope, rel string) (source, bool) {
	for _, src := range sources {
		if src.scope == scope && src.covers(rel) {
			src.path = rel
			return src, true
		}
	}
	return source{}, false
}

func (s source) covers(rel string) bool {
	below, inside := strings.CutPrefix(rel, s.path+"/")
	switch {
	case s.tree:
		return inside && strings.HasSuffix(rel, s.ext)
	case s.skills:
		dir, file := path.Split(below)
		return inside && file == skillFile && strings.Count(dir, "/") == 1
	}
	return rel == s.path
}

func (s source) json() bool { return strings.HasSuffix(strings.ToLower(s.path), ".json") }

func (s source) format() string {
	switch {
	case s.json():
		return "json"
	case s.kind == hookKind:
		return "script"
	case strings.HasSuffix(s.path, ".txt"):
		return "text"
	}
	return "markdown"
}

// Entry is one settings file, or a place that could not be read (Error).
type Entry struct {
	Path    string `json:"path"`
	Scope   string `json:"scope"`
	Kind    string `json:"kind"`
	Format  string `json:"format"`
	Tracked bool   `json:"tracked"`
	Writer  string `json:"writer"`
	Error   string `json:"error,omitempty"`

	src  source
	root folder // where the file is, and its name there
	name string
	mode fs.FileMode // for a file that comes back, 0 when unknown
}

// discovery finds the files of every source. Something that exists and cannot
// be read becomes an entry with an error, never a silent gap: a save would
// take the gap for a deletion.
type discovery struct {
	c       Config
	entries map[string]Entry
}

func (c Config) entry(src source, rel string) Entry {
	src.path = rel
	root, name := c.file(src, rel)
	return Entry{
		Path: filepath.Join(root.given, filepath.FromSlash(name)), Scope: src.scope, Kind: src.kind,
		Format: src.format(), Writer: src.writer, src: src, root: root, name: name,
	}
}

// add takes in the file rel of src when it exists.
func (d discovery) add(src source, rel string) {
	e := d.c.entry(src, rel)
	d.put(e, e.root.place().stat(e.name))
}

func (d discovery) put(e Entry, err error) {
	if missing(err) {
		return
	}
	if err != nil {
		e.Error = errorText(err)
	}
	if _, seen := d.entries[e.Path]; !seen {
		d.entries[e.Path] = e
	}
}

func (d discovery) scan(src source) {
	if src.tree || src.skills {
		d.scanFolder(src, src.path)
		return
	}
	d.add(src, src.path)
}

func (d discovery) scanFolder(src source, dir string) {
	at := d.c.entry(src, dir)
	items, err := at.root.place().list(at.name)
	if err != nil {
		d.put(at, err)
		return
	}
	for _, item := range items {
		rel := dir + "/" + item.Name()
		switch {
		case item.Type()&fs.ModeSymlink != 0:
			d.put(d.c.entry(src, rel), errLink)
		case src.skills && item.IsDir():
			d.add(src, rel+"/"+skillFile)
		case item.IsDir():
			d.scanFolder(src, rel)
		case src.covers(rel):
			d.add(src, rel)
		}
	}
}
