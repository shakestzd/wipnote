package worktree

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// personalIgnored lists the ignored files at path that nothing proves a tool
// makes again. Git status does not show them, and removing the worktree deletes
// them.
func personalIgnored(path string) ([]string, error) {
	ignored, err := listIgnored(path, "--exclude-standard")
	if err != nil || len(ignored) == 0 {
		return nil, err
	}
	tracked, err := listFiles(path, "--cached", "--", ":(glob)**/package.json")
	if err != nil {
		return nil, err
	}
	packages := map[string]bool{}
	for _, name := range tracked {
		packages[name] = true
	}
	return slices.DeleteFunc(ignored, func(name string) bool {
		return rebuildable(name, packages) || managedGitignore(path, name)
	}), nil
}

// rebuildable reports that a tool makes the ignored file name again. A folder's
// name alone proves nothing. The evidence is a tracked package.json, one of
// packages, beside a node_modules folder, or a compiled .pyc file directly in
// __pycache__. Git lists what is in a folder but does not follow a link, so a
// linked node_modules is no match. A name that ends in a slash is a repository
// of its own, which can hold commits.
func rebuildable(name string, packages map[string]bool) bool {
	dir, file := path.Split(name)
	if file == "" {
		return false
	}
	if path.Base(dir) == "__pycache__" && path.Ext(file) == ".pyc" {
		return true
	}
	project, _, found := strings.Cut("/"+name, "/node_modules/")
	return found && packages[strings.TrimPrefix(project+"/package.json", "/")]
}

// personalIgnoredWhy says which ignored files keep the worktree, or "".
func personalIgnoredWhy(path string) string {
	files, err := personalIgnored(path)
	if err != nil {
		return "ignored file check failed: " + firstLine(err.Error())
	}
	if len(files) == 0 {
		return ""
	}
	const named = 3
	list := strings.Join(files[:min(len(files), named)], ", ")
	if more := len(files) - named; more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}
	return "it holds git-ignored files that may not be rebuildable: " + list
}

// listIgnored lists the untracked files at path that the given rules ignore.
func listIgnored(path string, rules ...string) ([]string, error) {
	return listFiles(path, append([]string{"--others", "--ignored"}, rules...)...)
}

// listFiles runs git ls-files with args at path.
func listFiles(path string, args ...string) ([]string, error) {
	out, err := exec.Command("git", append([]string{"-C", path, "ls-files", "-z"}, args...)...).Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files %s: %w", strings.Join(args, " "), err)
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
}

// managedGitignore reports that name is the policy file as wipnote writes it.
func managedGitignore(path, name string) bool {
	if name != ".wipnote/.gitignore" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(path, filepath.FromSlash(name)))
	return err == nil && bytes.Equal(data, []byte(wipnoteGitignoreContent))
}
