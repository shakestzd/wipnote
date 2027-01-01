package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloudOpenMissingAndHelp(t *testing.T) {
	newCloudProject(t)
	if _, err := runCLI(t, "cloud", "env", "open"); err == nil || !strings.Contains(err.Error(), "wipnote cloud env write") {
		t.Error(err)
	}
	wantText(t, "help", mustCLI(t, "cloud", "env", "--help"), "wipnote cloud env open", "Antigravity", "macOS and Linux", "prints the path")
	wantText(t, "open help", mustCLI(t, "cloud", "env", "open", "--help"), "macOS and Linux", "prints the path")
}

func TestCloudOpenReplacesPrivateFile(t *testing.T) {
	p, _ := newCloudProject(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mustCLI(t, "cloud", "env", "write")
	old := openCloudPage
	defer func() { openCloudPage = old }()
	var opened string
	openCloudPage = func(path string) error { opened = path; return nil }
	path := strings.TrimSpace(mustCLI(t, "cloud", "env", "open"))
	cache, err := os.UserCacheDir()
	if err != nil || opened != path || !strings.HasPrefix(path, cache+string(filepath.Separator)) {
		t.Fatal(path, opened, err)
	}
	wantText(t, "page", readText(t, path), "acme/app")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	extGit(t, p.code, "remote", "set-url", "origin", "https://example.org/team/other")
	openCloudPage = func(string) error { return errors.New("no browser") }
	out, err := runCLI(t, "cloud", "env", "open")
	if err == nil || !strings.Contains(err.Error(), "no browser") || !strings.Contains(out, path) {
		t.Fatal(out, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	wantText(t, "replacement", readText(t, path), "Add your project's repository")
	p.assertCodeRepoClean(t)
}

func TestCloudOlderSettings(t *testing.T) {
	_, file := newCloudProject(t)
	old := openCloudPage
	defer func() { openCloudPage = old }()
	openCloudPage = func(string) error { return nil }
	for _, pair := range [][2]string{
		{"as_root apt-get update -qq && as_root apt-get install", "apt-get update -qq && apt-get install"},
		{"install_wipnote ", "WIPNOTE_BIN_DIR=/usr/local/bin WIPNOTE_SETUP_STRICT=1 bash "},
	} {
		mustCLI(t, "cloud", "env", "write")
		before := readText(t, file)
		if strings.Count(before, pair[0]) != 2 {
			t.Fatal(pair[0])
		}
		writeTestFile(t, file, strings.ReplaceAll(before, pair[0], pair[1]))
		for _, args := range [][]string{{"show"}, {"open"}, {"export", t.TempDir()}} {
			checkCloudWarning(t, args, "these settings are from an older wipnote, run `wipnote cloud env write` to update them\n")
		}
		editFile(t, file, pair[1], "echo edited ")
		checkCloudWarning(t, []string{"show"}, "")
		writeTestFile(t, file, before)
	}
}

func checkCloudWarning(t *testing.T, args []string, want string) {
	t.Helper()
	root := buildRoot()
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(append([]string{"cloud", "env"}, args...))
	if err := root.Execute(); err != nil || stderr.String() != want || strings.Contains(stdout.String(), "older wipnote") {
		t.Errorf("%v: err=%v stderr=%q want %q", args, err, stderr.String(), want)
	}
}
