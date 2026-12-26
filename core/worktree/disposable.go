package worktree

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// disposableNames are ignored files and folders that a tool makes again. The
// list is short on purpose: a name that people also use for their own files,
// such as build or dist, is not in it, and then the worktree stays.
var disposableNames = []string{
	"node_modules", "__pycache__/", ".pytest_cache/", ".mypy_cache/", ".ruff_cache/", ".DS_Store",
}

// personalPatterns are managed .wipnote patterns for files that a person made.
var personalPatterns = []string{"scratch/", "config.local.json"}

// personalIgnored lists the ignored files at path that a person may want:
// all but the disposable ones and wipnote's own runtime files. Git status does
// not show them, and removing the worktree deletes them.
func personalIgnored(path string) ([]string, error) {
	ignored, err := listIgnored(path, "--exclude-standard")
	if err != nil || len(ignored) == 0 {
		return nil, err
	}
	var args []string
	for _, p := range slices.Concat(disposableNames, runtimePatterns()) {
		args = append(args, "--exclude="+p)
	}
	disposable, err := listIgnored(path, args...)
	if err != nil {
		return nil, err
	}
	skip := map[string]bool{}
	for _, name := range disposable {
		skip[name] = true
	}
	return slices.DeleteFunc(ignored, func(name string) bool {
		return skip[name] && !madeByPerson(name) || managedGitignore(path, name)
	}), nil
}

// madeByPerson reports a file under .wipnote that personalPatterns names. A
// draft such as scratch/notes.log also fits a runtime pattern, and it stays. Case
// is ignored, as git does when it matches the runtime patterns on a disk that
// ignores case.
func madeByPerson(name string) bool {
	rest, ok := strings.CutPrefix(strings.ToLower(name), ".wipnote/")
	return ok && slices.ContainsFunc(personalPatterns, func(p string) bool {
		return strings.Contains("/"+rest+"/", "/"+strings.TrimSuffix(p, "/")+"/")
	})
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
	return "it holds git-ignored files that are not build output: " + list
}

// listIgnored lists the untracked files at path that the given rules ignore.
func listIgnored(path string, rules ...string) ([]string, error) {
	args := append([]string{"-C", path, "ls-files", "-z", "--others", "--ignored"}, rules...)
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("list ignored files: %w", err)
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
}

// runtimePatterns is the managed .wipnote/.gitignore policy as patterns from
// the top of the worktree, without the files a person made.
func runtimePatterns() []string {
	var out []string
	for _, p := range missingPatterns("") {
		if slices.Contains(personalPatterns, p) {
			continue
		}
		// As in any .gitignore, a pattern with no inner slash matches at any depth.
		if !strings.Contains(strings.TrimSuffix(p, "/"), "/") {
			p = "**/" + p
		}
		out = append(out, "/.wipnote/"+p)
	}
	return out
}

// managedGitignore reports that name is the policy file as wipnote writes it.
func managedGitignore(path, name string) bool {
	if name != ".wipnote/.gitignore" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(path, filepath.FromSlash(name)))
	return err == nil && bytes.Equal(data, []byte(wipnoteGitignoreContent))
}
