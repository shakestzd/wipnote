package config

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const gitTimeout = 10 * time.Second

// runGit runs git without the person's settings and without the variables
// that would point it at another repository or index.
func runGit(input string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Stdin = strings.NewReader(input)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	out, err := cmd.Output()
	return string(out), err
}

func repositoryFor(path string) (string, error) {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		switch _, err := os.Lstat(filepath.Join(dir, ".git")); {
		case err == nil:
			return dir, nil
		case !missing(err):
			return "", err
		case dir == filepath.Dir(dir):
			return "", nil
		}
	}
}

// markTracked sets Tracked on the files that a repository of the person holds.
func markTracked(entries []Entry) error {
	repos := map[string]map[string]int{}
	for i, e := range entries {
		dir, err := repositoryFor(e.Path)
		if err != nil && e.Error != "" {
			continue // the entry already says that it cannot be read
		}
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
		repos[dir][filepath.ToSlash(rel)] = i
	}
	for dir, paths := range repos {
		args := []string{"-C", dir, "ls-files", "-z", "--"}
		for path := range paths {
			args = append(args, ":(literal,icase)"+path)
		}
		out, err := runGit("", args...)
		if err != nil {
			return fmt.Errorf("ask git which files are tracked in %s: %w", dir, err)
		}
		// git can hold a file by a name with other letter case, on a disk where
		// both names open it.
		for held := range strings.SplitSeq(out, "\x00") {
			for path, i := range paths {
				if path == held || strings.EqualFold(path, held) && sameFile(filepath.Join(dir, held), entries[i].Path) {
					entries[i].Tracked = true
				}
			}
		}
	}
	return nil
}

const (
	economizer       = "Claude Code, likely also TokenEconomizer (permissions.deny)"
	economizerMarker = "# added by TokenEconomizer (per-user tool deny list)\n/.claude/settings.local.json"
)

// localWriter tells whether a tool likely maintains the project's local
// settings: its mark is about the file, not about one rule in it.
func localWriter(project folder) string {
	out, err := runGit("", "-C", project.real, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err == nil {
		name := strings.TrimSpace(out)
		data, _ := place{filepath.Dir(name)}.read(filepath.Base(name))
		if strings.Contains(string(data), economizerMarker) {
			return economizer
		}
	}
	return "Claude Code"
}
