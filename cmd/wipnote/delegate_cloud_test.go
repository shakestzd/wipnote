package main

import (
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func cloudFixture(t *testing.T) (externalProject, string, string) {
	t.Helper()
	p, path := newCloudProject(t)
	root := filepath.Dir(filepath.Dir(path))
	id := newStoreFeature(t, root, "Check the parser")
	remote := filepath.Join(p.base, "remote")
	extGit(t, p.code, "clone", "-q", "--bare", ".", remote)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(p.base, "gitconfig"))
	extGit(t, p.code, "config", "--global", "url."+remote+".insteadOf", "https://github.com/acme/app")
	t.Setenv("PATH", p.base+":"+os.Getenv("PATH"))
	t.Setenv("HERDR_PANE_ID", "")
	for name, script := range map[string]string{"gh": "exit 1", "codex": `if [ "$1" = --version ]; then echo codex-cli 0.180.0; exit; fi
case "$*" in
 "exec --cloud --json "*"Check the parser"*) answer=checked;;
 "exec resume --cloud --json thread-1 again") answer=again;;
 *) exit 1;;
esac
echo '{"type":"thread.started","thread_id":"thread-1"}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"'$answer'"}}'
echo '{"type":"turn.completed"}'`} {
		if err := os.WriteFile(filepath.Join(p.base, name), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return p, root, id
}

func TestCloudWorkerCommands(t *testing.T) {
	p, root, id := cloudFixture(t)
	if _, err := runCLI(t, "delegate", "spawn", "remote", "--cloud", "--harness", "claude", "--work-item", id); err == nil || !strings.Contains(err.Error(), "Herdr") || !strings.Contains(err.Error(), "codex") {
		t.Fatal(err)
	}
	fakeLoad(t, session.MachineLoad{PerCore: 80}, nil)
	out := mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	if !strings.Contains(out, "cloud env write") || !strings.Contains(out, "codex") {
		t.Fatal(out)
	}
	if out := mustCLI(t, "delegate", "list", "--json"); !strings.Contains(out, "remote") || !strings.Contains(out, "cloud") {
		t.Fatal(out)
	}
	if out := mustCLI(t, "delegate", "wait", "remote", "--timeout", "5s"); !strings.Contains(out, "checked") {
		t.Fatal(out)
	}
	if out := mustCLI(t, "delegate", "list", "--json"); !strings.Contains(out, `"done"`) {
		t.Fatal(out)
	}
	mustCLI(t, "delegate", "send", "remote", "again")
	if out := mustCLI(t, "delegate", "watch", "remote", "--timeout", "5s"); !strings.Contains(out, "again") {
		t.Fatal(out)
	}
	sha := publishCloudWork(t, p, out)
	if out := mustCLI(t, "delegate", "result", "remote"); !strings.Contains(out, "again") || !strings.Contains(out, "ci") {
		t.Fatal(out)
	}
	data, err := os.ReadFile(filepath.Join(root, ".wipnote", "features", id+".html"))
	if err != nil || !strings.Contains(string(data), sha) {
		t.Fatal("missing commit link", err)
	}
	if _, err := runCLI(t, "delegate", "stop", "remote"); err == nil || !strings.Contains(err.Error(), "thread-1") {
		t.Fatal(err)
	}
	out = mustCLI(t, "delegate", "run", "--work-item", id, "--", "codex", "exec", "--cloud", "Review")
	if !strings.Contains(out, "checked") {
		t.Fatal(out)
	}
	rows, err := delegationledger.NewStore(filepath.Join(root, ".wipnote")).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
}
func TestCloudCap(t *testing.T) {
	rows := make([]delegationledger.Record, 6)
	for i := range rows {
		rows[i].Mode = "interactive"
	}
	if err := cloudRoom(rows, "new"); err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		rows[i].Mode = "cloud"
	}
	if err := cloudRoom(rows, "new"); err == nil {
		t.Fatal("no cloud cap")
	}
}
func TestCloudNamedEnvironment(t *testing.T) {
	_, path := newCloudProject(t)
	mustCLI(t, "cloud", "env", "write")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, append(data, []byte("\ncodex_environment: env-example\nclaude_environment: env-two\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	mustCLI(t, "cloud", "env", "write")
	for harness, want := range map[string]string{"codex": "env-example", "claude": "env-two"} {
		var warning strings.Builder
		if got := cloudEnvironment(&warning, filepath.Dir(path), harness); got != want || !strings.Contains(warning.String(), "cloud env open") {
			t.Fatal(got, warning.String())
		}
	}
}

func publishCloudWork(t *testing.T, p externalProject, out string) string {
	t.Helper()
	branch := regexp.MustCompile(`delegate/dlg-[0-9a-f]+`).FindString(out)
	if branch == "" {
		t.Fatal(out)
	}
	extGit(t, p.code, "checkout", "-b", branch)
	extGit(t, p.code, "commit", "--allow-empty", "-m", "check parser")
	sha := extGit(t, p.code, "rev-parse", "HEAD")
	extGit(t, p.code, "push", "origin", branch)
	extGit(t, p.code, "checkout", "main")
	return sha
}
