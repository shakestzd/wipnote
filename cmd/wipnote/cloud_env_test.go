package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newCloudProject is a code repo with a Go module, a CI workflow and a git
// origin. Its store is the app's, in a temporary home.
func newCloudProject(t *testing.T) (externalProject, string) {
	t.Helper()
	p := newExternalProject(t)
	if err := os.MkdirAll(filepath.Join(p.code, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.write(t, "go.mod", "module app\n\ngo 1.25.0\n")
	p.write(t, ".github/workflows/ci.yml", "on: pull_request\njobs: {a: {steps: [{run: sudo apt-get install -y jq, env: {MODE: test}}]}}\n")
	extGit(t, p.code, "add", ".")
	extGit(t, p.code, "commit", "-q", "-m", "app")
	extGit(t, p.code, "remote", "add", "origin", "https://github.com/acme/app")
	return p, filepath.Join(p.store(t), ".wipnote", cloudEnvFile)
}

func mustCLI(t *testing.T, args ...string) string {
	t.Helper()
	out, err := runCLI(t, args...)
	if err != nil {
		t.Fatalf("wipnote %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func wantText(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%s is missing %q:\n%s", what, part, text)
		}
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// editFile replaces text in a file the way a person would.
func editFile(t *testing.T, path, from, to string) {
	t.Helper()
	text := readText(t, path)
	if !strings.Contains(text, from) {
		t.Fatalf("%s has no %q:\n%s", path, from, text)
	}
	writeTestFile(t, path, strings.Replace(text, from, to, 1))
}

func TestCloudEnvWriteStoresTheDefinitionOutsideTheRepo(t *testing.T) {
	p, file := newCloudProject(t)
	out := mustCLI(t, "cloud", "env", "write")
	wantText(t, "write", out, "Go 1.25.0 in .", "added step go-mod-root", "added variable MODE", file, "wipnote cloud env show")
	wantText(t, "the file", readText(t, file), "name: app", "network: limited", "MODE: test", "install -y -qq jq", "generated:")
	p.assertCodeRepoClean(t)

	before := readText(t, file)
	wantText(t, "a second write", mustCLI(t, "cloud", "env", "write"), "nothing changed")
	if after := readText(t, file); after != before {
		t.Errorf("the second write changed the file:\n%s", after)
	}
}

func TestCloudEnvWriteKeepsAnEditAndSaysWhatChanged(t *testing.T) {
	p, file := newCloudProject(t)
	mustCLI(t, "cloud", "env", "write")
	editFile(t, file, "MODE: test", "MODE: debug")
	p.write(t, ".github/workflows/ci.yml", "on: pull_request\njobs: {a: {steps: [{run: sudo apt-get install -y jq ripgrep, env: {MODE: test}}]}}\n")

	out := mustCLI(t, "cloud", "env", "write")
	wantText(t, "write", out, "changed step apt", "changed check apt")
	if strings.Contains(out, "MODE") {
		t.Errorf("write reports the edit as a change:\n%s", out)
	}
	wantText(t, "the file", readText(t, file), "MODE: debug", "jq ripgrep")
}

func TestCloudEnvRefusesASecretInEveryCommand(t *testing.T) {
	_, file := newCloudProject(t)
	mustCLI(t, "cloud", "env", "write")
	editFile(t, file, "MODE: test", "MODE: test\n  DB_PASSWORD: hunter2")
	before := readText(t, file)
	for _, args := range [][]string{{"write"}, {"open"}, {"show"}, {"export", t.TempDir()}} {
		out, err := runCLI(t, append([]string{"cloud", "env"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "DB_PASSWORD") || !strings.Contains(err.Error(), file) {
			t.Errorf("%v: err = %v, want a refusal that names the variable and the file", args, err)
		}
		if err != nil && strings.Contains(err.Error()+out, "hunter2") {
			t.Errorf("%v: the value was printed: %v\n%s", args, err, out)
		}
	}
	if readText(t, file) != before {
		t.Error("the refused write changed the file")
	}
}

func TestCloudEnvShowPrintsAllTargets(t *testing.T) {
	p, _ := newCloudProject(t)
	if _, err := runCLI(t, "cloud", "env", "show"); err == nil || !strings.Contains(err.Error(), "wipnote cloud env write") {
		t.Errorf("before a write: err = %v, want the command to run first", err)
	}
	mustCLI(t, "cloud", "env", "write")
	wantText(t, "show", mustCLI(t, "cloud", "env", "show"), "Claude environment", "  1. ", "Add environment", "Codex environment", "Publish", "MODE=test", "Antigravity environment")
	p.assertCodeRepoClean(t)
}

func TestCloudEnvExportWritesTheTwoFiles(t *testing.T) {
	p, _ := newCloudProject(t)
	mustCLI(t, "cloud", "env", "write")
	folder := filepath.Join(p.base, "out", "new")
	script, variables := filepath.Join(folder, "wipnote-cloud-setup.sh"), filepath.Join(folder, "wipnote-cloud-variables.env")
	wantText(t, "export", mustCLI(t, "cloud", "env", "export", folder), script, variables)
	wantText(t, "the script", readText(t, script), "#!/usr/bin/env bash", "https://github.com/acme/app", "scripts/cloud-env-setup.sh")
	wantText(t, "the variables", readText(t, variables), "MODE=test\n")
	p.assertCodeRepoClean(t)
}

func TestCloudEnvExportRefusesTheProjectsRepository(t *testing.T) {
	p, _ := newCloudProject(t)
	mustCLI(t, "cloud", "env", "write")
	link, worktree := filepath.Join(p.base, "link"), filepath.Join(p.base, "worktree")
	if err := os.Symlink(p.code, link); err != nil {
		t.Fatal(err)
	}
	extGit(t, p.code, "worktree", "add", "-q", "-b", "other", worktree)
	for _, folder := range []string{".", "new/folder", p.code, filepath.Join(link, "x"), filepath.Join(worktree, "x")} {
		_, err := runCLI(t, "cloud", "env", "export", folder)
		if err == nil || !strings.Contains(err.Error(), "repository") {
			t.Errorf("%s: err = %v, want a refusal", folder, err)
		}
	}
	p.assertCodeRepoClean(t)
	if out := extGit(t, worktree, "status", "--porcelain"); out != "" {
		t.Errorf("the worktree is dirty:\n%s", out)
	}
}
