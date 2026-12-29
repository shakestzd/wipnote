package needs

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// skippedDirs hold files that are not the project's own: dependencies, and
// the small sample projects tests run on.
var skippedDirs = map[string]bool{"node_modules": true, "vendor": true, "testdata": true, "fixture": true, "fixtures": true}

// visit is the fs.WalkDirFunc that reads each manifest and script.
func (r *reader) visit(file string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if entry.IsDir() {
		if file != "." && r.skipDir(file) {
			return fs.SkipDir
		}
		return nil
	}
	switch {
	case path.Base(file) == "go.mod":
		return r.readGoMod(file)
	case path.Base(file) == "package.json":
		return r.readPackageJSON(file)
	case path.Ext(file) == ".sh" && entry.Type().IsRegular():
		return r.readScript(file)
	}
	return nil
}

// skipDir also skips a folder with its own .git: another checkout.
func (r *reader) skipDir(dir string) bool {
	base := path.Base(dir)
	return skippedDirs[base] || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") || r.exists(path.Join(dir, ".git"))
}

func (r *reader) exists(file string) bool {
	_, err := fs.Stat(r.root, file)
	return err == nil
}

var goVersion = regexp.MustCompile(`(?m)^(?:go |toolchain go)(\S+)`)

// readGoMod records a module. A toolchain line comes after the go line and
// names the newer version, so the last match counts.
func (r *reader) readGoMod(file string) error {
	body, err := fs.ReadFile(r.root, file)
	if err != nil {
		return err
	}
	module := GoModule{Dir: path.Dir(file)}
	if found := goVersion.FindAllSubmatch(body, -1); found != nil {
		module.Version = string(found[len(found)-1][1])
	}
	r.needs.Go = append(r.needs.Go, module)
	return nil
}

var resolvedHost = regexp.MustCompile(`"resolved":\s*"https://([^/"@:]+)[/:]`)

// readPackageJSON records a folder that npm ci can install.
func (r *reader) readPackageJSON(file string) error {
	body, err := fs.ReadFile(r.root, file)
	if err != nil {
		return err
	}
	var manifest struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		Workspaces      any               `json:"workspaces"`
	}
	if err := json.Unmarshal(body, &manifest); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	dir := path.Dir(file)
	lock := path.Join(dir, "package-lock.json")
	switch {
	case len(manifest.Dependencies)+len(manifest.DevDependencies) == 0 && manifest.Workspaces == nil:
		return nil
	case !r.exists(lock):
		// A workspace member has no lock file of its own.
		if !r.packageAbove(dir) {
			r.uncovered("%s has no package-lock.json beside it", file)
		}
		return nil
	}
	body, err = fs.ReadFile(r.root, lock)
	if err != nil {
		return err
	}
	for _, m := range resolvedHost.FindAllSubmatch(body, -1) {
		r.addHost(string(m[1]))
	}
	r.needs.NPM = append(r.needs.NPM, dir)
	return nil
}

// packageAbove reports whether a folder above dir has a package.json.
func (r *reader) packageAbove(dir string) bool {
	for dir != "." {
		dir = path.Dir(dir)
		if r.exists(path.Join(dir, "package.json")) {
			return true
		}
	}
	return false
}

var shellcheckDirective = regexp.MustCompile(`(?m)^\s*# shellcheck \w+=`)

// readScript looks for shellcheck directives: a script that has one is
// checked with shellcheck, which GitHub's runners have and cloud images lack.
func (r *reader) readScript(file string) error {
	body, err := fs.ReadFile(r.root, file)
	if err != nil {
		return err
	}
	if shellcheckDirective.Match(body) {
		r.needs.Packages = append(r.needs.Packages, "shellcheck")
	}
	return nil
}
