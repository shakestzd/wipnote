// Package config reads, versions and edits the settings files of Claude Code.
//
// Three rules hold everywhere. safe is the one decision on what is shown or
// stored. place is the one way to open a file whose content is shown, stored or
// changed: it follows no link. change is the one way to write a settings file:
// under a lock, after a backup, and only when the file still holds what was
// read. Why shows rules only, and follows links as Claude Code does.
package config

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/claudesettings"
	"github.com/shakestzd/wipnote/core/filelock"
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
	importsName  = "user/imports/"
)

func (c Config) lens(scope string) lens { return newLens(c.home, c.project, scope == projectScope) }

// projectName is the project's folder in the history: a hash of its real
// path, so it names one project only and does not show the path.
func (c Config) projectName() string { return "projects/" + hash(c.project.real) + "/" }

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:16])
}

// storedName is the name of a settings file in the history. An imported file
// can lie in any folder below home, so its name is a hash too.
func (c Config) storedName(src source, rel string) string {
	switch {
	case src.scope == projectScope:
		return c.projectName() + rel
	case src.kind == importKind:
		return importsName + hash(rel) + path.Ext(rel)
	}
	return "user/" + rel
}

// sourceOf is the inverse: the scope and the source of a stored name.
func (c Config) sourceOf(name string) (source, error) {
	if strings.HasPrefix(name, importsName) {
		return source{scope: userScope, path: name, kind: importKind}, nil
	}
	scope, rel := userScope, strings.TrimPrefix(name, "user/")
	if c.project.real != "" && strings.HasPrefix(name, c.projectName()) {
		scope, rel = projectScope, strings.TrimPrefix(name, c.projectName())
	}
	if src, ok := sourceFor(scope, rel); ok && c.storedName(src, rel) == name {
		return src, nil
	}
	return source{}, errors.New("not the name of a settings file of this user or project")
}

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

// usualFolder refuses a folder that CLAUDE_CONFIG_DIR names. The history and
// the records for Undo name the user's files by their usual place only, so the
// files of two folders would mix there.
func (c Config) usualFolder() error {
	if c.claude.given == "" {
		return nil
	}
	return errors.New("versions and changes work without CLAUDE_CONFIG_DIR only; unset it to use the files in ~/.claude")
}

// lock excludes other wipnote commands that write settings or history. Other
// programs do not know this lock: see place.replace.
func (c Config) lock() (func(), error) {
	if err := c.usualFolder(); err != nil {
		return nil, err
	}
	p := c.home.place()
	if _, err := p.folder(historyDir, true); err != nil {
		return nil, err
	}
	if err := p.stat(historyDir + filelock.LockSuffix); err != nil && !missing(err) {
		return nil, err
	}
	return filelock.GuardStrict(filepath.Join(c.home.real, historyDir))
}
