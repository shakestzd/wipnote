// Package config reads the settings files of Claude Code: it lists them, shows
// one, and finds the rule that denies a tool.
//
// safe is the one decision on what is shown. place is the one way to open a
// file whose content is shown: it follows no link. Why shows rules only, and
// follows links as Claude Code does.
package config

import (
	"cmp"
	"errors"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// Config is one user's settings together with one project's. claude is the
// folder that stands in for ~/.claude, or empty when there is none.
type Config struct{ home, claude, project folder }

// folder is a root of settings files: the path as given, and the real one.
type folder struct{ given, real string }

func newFolder(dir string) (folder, error) {
	given, err := filepath.Abs(dir)
	if err != nil {
		return folder{}, err
	}
	real, err := filepath.EvalSymlinks(given)
	return folder{given, real}, err
}

func (f folder) place() place { return place{f.real} }

// rel is path below the folder, or "".
func (f folder) rel(path string) string {
	for _, dir := range []string{f.given, f.real} {
		if dir == "" {
			continue
		}
		if rel, err := filepath.Rel(dir, path); err == nil && rel != "." && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return ""
}

// New opens the settings below home, or below CLAUDE_CONFIG_DIR when it is set,
// and below project. In the home folder itself there is no project, because
// both would name the same files.
func New(home, project string) (Config, error) {
	h, err := newFolder(home)
	if err != nil {
		return Config{}, err
	}
	p, err := newFolder(project)
	if err != nil {
		return Config{}, err
	}
	if p.real == h.real {
		p = folder{}
	}
	claude, err := claudeFolder(claudesettings.ConfigDir())
	return Config{h, claude, p}, err
}

// claudeFolder is the folder that CLAUDE_CONFIG_DIR names. Claude Code makes
// it at its first start, so it may be missing.
func claudeFolder(dir string) (folder, error) {
	if dir == "" {
		return folder{}, nil
	}
	f, err := newFolder(dir)
	if missing(err) {
		return folder{f.given, f.given}, nil
	}
	return f, err
}

const (
	userScope    = "user"
	projectScope = "project"
)

func (c Config) lens(scope string) lens { return newLens(c.home, c.project, scope == projectScope) }

const claudeDir = ".claude/"

// file finds a settings file: the folder it is in, and its name there. rel is
// its usual name, below the home folder or the project.
func (c Config) file(src source, rel string) (folder, string) {
	switch {
	case src.scope == projectScope:
		return c.project, rel
	case c.claude.given != "" && src.kind != importKind:
		return c.claude, strings.TrimPrefix(rel, claudeDir) // also holds .claude.json
	}
	return c.home, rel
}

// userName is the inverse of file for a user's settings file, or "".
func (c Config) userName(path string) string {
	if c.claude.given == "" {
		return c.home.rel(path)
	}
	rel := c.claude.rel(path)
	if rel == "" || rel == stateFile {
		return rel
	}
	return claudeDir + rel
}

// absolute is the full path of an argument. A relative one starts at the project.
func (c Config) absolute(arg string) string {
	if filepath.IsAbs(arg) {
		return filepath.Clean(arg)
	}
	return filepath.Join(cmp.Or(c.project.given, c.home.given), arg)
}

// locate finds the settings file that an argument names.
func (c Config) locate(arg string) (source, string, error) {
	arg = c.absolute(arg)
	if rel := c.project.rel(arg); rel != "" {
		if src, ok := sourceFor(projectScope, rel); ok {
			return src, rel, nil
		}
	}
	if rel := c.userName(arg); rel != "" {
		if src, ok := sourceFor(userScope, rel); ok {
			return src, rel, nil
		}
	}
	if rel := c.home.rel(arg); rel != "" && importable(rel) {
		return importSource, rel, nil
	}
	return source{}, "", errors.New("not a settings file that wipnote knows (see wipnote config list)")
}
