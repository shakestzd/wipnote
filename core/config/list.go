package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type Entry struct {
	root    string
	Path    string `json:"path"`
	Scope   string `json:"scope"`
	Kind    string `json:"kind"`
	Format  string `json:"format"`
	Tracked bool   `json:"tracked"`
	Writer  string `json:"writer"`
	Error   string `json:"error,omitempty"`
}

// List reports malformed files independently so other entries remain visible.
func List(home, project string) ([]Entry, error) {
	entries, err := discover(home, project)
	for i, e := range entries {
		if e.Error != "" {
			continue
		}
		if _, readErr := e.read(); readErr != nil {
			entries[i].Error = readErr.Error()
		}
	}
	return entries, err
}

func inventory(home, project string) ([]Entry, error) {
	entries, err := discover(home, project)
	valid := entries[:0]
	for _, e := range entries {
		if e.Error == "" {
			valid = append(valid, e)
		}
	}
	return valid, err
}

func discover(home, project string) ([]Entry, error) {
	home, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	project, err = filepath.Abs(project)
	if err != nil {
		return nil, err
	}
	files := inventoryMap{}
	user := func(path, kind, writer string) { files.add(home, path, "user", kind, writer) }
	user(".claude/settings.json", "settings", "person, /config, /plugin, config-doctor")
	user(".claude/settings.local.json", "settings", "Claude Code")
	user(".claude/CLAUDE.md", "instructions", "person")
	user(".claude.json", "state", "Claude Code, claude mcp add")
	user(".claude/plugins/installed_plugins.json", "plugins", "claude plugin install")
	user(".claude/plugins/known_marketplaces.json", "marketplaces", "claude plugin marketplace add")
	files.imports(home)
	files.tree(home, "agents", "agent", "person", "user")
	files.tree(home, "commands", "command", "person", "user")
	files.tree(home, "hooks", "hook", "person", "user")
	files.skills(home, "user", "person and installers")
	files.skills(project, "project", "team")
	files.tree(project, "rules", "rule", "team", "project")
	for path, kind := range map[string]string{".claude/settings.json": "settings", ".claude/settings.local.json": "settings", ".mcp.json": "mcp", "CLAUDE.md": "instructions", "AGENTS.md": "instructions"} {
		writer := "team"
		if path == ".claude/settings.local.json" {
			writer = localWriter(project)
		}
		files.add(project, path, "project", kind, writer)
	}

	entries := make([]Entry, 0, len(files))
	for _, e := range files {
		entries = append(entries, e)
	}
	if err := markTracked(entries); err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, nil
}

type inventoryMap map[string]Entry

func (files inventoryMap) add(root, path, scope, kind, writer string) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	if err := checkPath(root, path); err != nil {
		files[path] = Entry{root: root, Path: path, Scope: scope, Kind: kind, Writer: writer, Error: err.Error()}
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	format := "markdown"
	if strings.HasSuffix(path, ".json") {
		format = "json"
	} else if strings.HasSuffix(path, ".txt") {
		format = "text"
	} else if kind == "hook" {
		format = "script"
	}
	files[path] = Entry{root: root, Path: path, Scope: scope, Kind: kind, Format: format, Writer: writer}
}

func (files inventoryMap) imports(home string) {
	pending := []string{filepath.Join(home, ".claude", "CLAUDE.md")}
	for len(pending) > 0 {
		current := pending[0]
		pending = pending[1:]
		if e, ok := files[current]; !ok || e.Error != "" {
			continue
		}
		b, err := files[current].raw()
		if err != nil {
			continue
		}
		for _, word := range strings.Fields(string(b)) {
			path, ok := strings.CutPrefix(word, "@")
			if !ok {
				continue
			}
			path = strings.TrimRight(path, ",.;)")
			switch filepath.Ext(path) {
			case ".md", ".json", ".txt":
			default:
				continue
			}
			if strings.HasPrefix(path, "~/") {
				path = filepath.Join(home, path[2:])
			}
			if !filepath.IsAbs(path) {
				path = filepath.Join(filepath.Dir(current), path)
			}
			path = filepath.Clean(path)
			if _, exists := files[path]; exists {
				continue
			}
			files.add(home, path, "user", "import", "person")
			if filepath.Ext(path) == ".md" {
				pending = append(pending, path)
			}
		}
	}
}

func (files inventoryMap) skills(root, scope, writer string) {
	dir := filepath.Join(root, ".claude", "skills")
	if err := checkPath(root, dir); err != nil {
		files[dir] = Entry{Path: dir, Scope: scope, Kind: "skill", Writer: writer, Error: err.Error()}
		return
	}
	dirs, _ := os.ReadDir(dir)
	for _, d := range dirs {
		files.add(root, filepath.Join(dir, d.Name(), "SKILL.md"), scope, "skill", writer)
	}
}

func (files inventoryMap) tree(root, dir, kind, writer, scope string) {
	base := filepath.Join(root, ".claude", dir)
	if err := checkPath(root, base); err != nil {
		files[base] = Entry{Path: base, Scope: scope, Kind: kind, Writer: writer, Error: err.Error()}
		return
	}
	filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (d.Type()&os.ModeSymlink != 0 || kind == "hook" || strings.HasSuffix(path, ".md")) {
			files.add(root, path, scope, kind, writer)
		}
		return nil
	})
}

func inventoryGit(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	return cmd
}

func trackedFile(path string) (bool, error) {
	entries := []Entry{{Path: path}}
	err := markTracked(entries)
	return entries[0].Tracked, err
}

func repositoryFor(path string) (string, error) {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return dir, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		if dir == filepath.Dir(dir) {
			return "", nil
		}
	}
}

func markTracked(entries []Entry) error {
	repos := map[string]map[string]int{}
	for i, e := range entries {
		if e.Error != "" {
			continue
		}
		dir, err := repositoryFor(e.Path)
		if err != nil {
			return err
		}
		if dir == "" {
			continue
		}
		rel, err := filepath.Rel(dir, e.Path)
		if err != nil {
			return err
		}
		if repos[dir] == nil {
			repos[dir] = map[string]int{}
		}
		repos[dir][rel] = i
	}
	for dir, paths := range repos {
		args := []string{"--literal-pathspecs", "ls-files", "-z", "--"}
		for path := range paths {
			args = append(args, path)
		}
		b, err := inventoryGit(dir, args...).Output()
		if err != nil {
			return fmt.Errorf("git tracking check for %s: %w", dir, err)
		}
		for path := range strings.SplitSeq(string(b), "\x00") {
			if i, ok := paths[path]; ok {
				entries[i].Tracked = true
			}
		}
	}
	return nil
}

func localWriter(project string) string {
	path, err := inventoryGit(project, "rev-parse", "--git-path", "info/exclude").Output()
	if err == nil {
		name := strings.TrimSpace(string(path))
		if !filepath.IsAbs(name) {
			name = filepath.Join(project, name)
		}
		b, _ := os.ReadFile(name)
		if strings.Contains(string(b), "# added by TokenEconomizer (per-user tool deny list)\n/.claude/settings.local.json") {
			return "Claude Code, TokenEconomizer (permissions.deny)"
		}
	}
	return "Claude Code"
}
