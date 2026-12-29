// Package config reads, versions and edits the settings files of Claude Code.
//
// Three rules hold everywhere. safe is the one decision on what is shown or
// stored. place is the one way to open a file. change is the one way to write
// a settings file: under a lock, after a backup, and only when the file still
// holds what was read.
package config

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/filelock"
)

// Config is one user's settings together with one project's.
type Config struct{ home, project folder }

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

// New opens the settings below home and project. In the home folder itself
// there is no project, because both would name the same files.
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
	return Config{h, p}, nil
}

const (
	userScope    = "user"
	projectScope = "project"
	importsName  = "user/imports/"
)

func (c Config) root(scope string) folder {
	if scope == projectScope {
		return c.project
	}
	return c.home
}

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
	for _, scope := range []string{projectScope, userScope} {
		if rel := c.root(scope).rel(arg); rel != "" {
			if src, ok := sourceFor(scope, rel); ok {
				return src, rel, nil
			}
		}
	}
	if rel := c.home.rel(arg); rel != "" && importable(rel) {
		return source{scope: userScope, path: rel, kind: importKind, writer: "person"}, rel, nil
	}
	return source{}, "", errors.New("not a settings file that wipnote knows (see wipnote config list)")
}

// lock excludes other wipnote commands that write settings or history. Other
// programs do not know this lock: see place.replace.
func (c Config) lock() (func(), error) {
	p := c.home.place()
	if _, err := p.folder(historyDir, true); err != nil {
		return nil, err
	}
	if err := p.stat(historyDir + filelock.LockSuffix); err != nil && !missing(err) {
		return nil, err
	}
	return filelock.GuardStrict(filepath.Join(c.home.real, historyDir))
}
