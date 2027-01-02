package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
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
	proveFixture(t, root)
	fakeLoad(t, session.MachineLoad{PerCore: 80}, nil)
	out := mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	if strings.Contains(out, "warning:") || !strings.Contains(out, "codex") {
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
	mustCLI(t, "delegate", "stop", "remote")
	if _, err := runCLI(t, "delegate", "send", "remote", "again"); err == nil || !strings.Contains(err.Error(), "closed") {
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
func proveFixture(t *testing.T, root string) string {
	t.Helper()
	mustCLI(t, "cloud", "env", "write")
	dir := filepath.Join(root, ".wipnote")
	path := filepath.Join(dir, cloudEnvFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, []byte("\ncodex_environment: env-example\nclaude_environment: env-two\n")...)
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	proof := fmt.Sprintf(`{"hash":"%x","passed":true}`, sha256.Sum256(data))
	if err = os.WriteFile(filepath.Join(dir, "cloud-proof-codex.json"), []byte(proof), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCloudNamedEnvironment(t *testing.T) {
	_, root, id := cloudFixture(t)
	spawn := func() {
		t.Helper()
		_, err := runCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
		if err == nil || !strings.Contains(err.Error(), "cloud probe") {
			t.Errorf("wanted probe guidance, got %v", err)
		}
	}
	spawn()
	path := proveFixture(t, root)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"env-new", "bad id", ""} {
		changed := strings.Replace(string(data), "env-example", value, 1)
		if err = os.WriteFile(path, []byte(changed), 0600); err != nil {
			t.Fatal(err)
		}
		spawn()
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(filepath.Dir(path), "cloud-proof-codex.json")); err != nil {
		t.Fatal(err)
	}
	spawn()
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

func TestCloudPaths(t *testing.T) {
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	outside := filepath.Join(p.base, "outside")
	if err := os.WriteFile(outside, []byte("again"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, "escape"); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{outside, "escape"} {
		_, err := runCLI(t, "delegate", "spawn", "outside", "--cloud", "--work-item", id, "--brief-file", file)
		if err == nil || !strings.Contains(err.Error(), "repository") {
			t.Errorf("spawn %v", err)
		}
	}
	p.write(t, "allowed", "review")
	// The same checkout through a link, as /tmp is on macOS.
	link := filepath.Join(p.base, "link")
	if err := os.Symlink(p.code, link); err != nil {
		t.Fatal(err)
	}
	mustCLI(t, "delegate", "spawn", "linked", "--cloud", "--work-item", id, "--brief-file", filepath.Join(link, "allowed"))
	// A folder link that leaves the checkout stays refused.
	if err := os.Symlink(p.base, "away"); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "delegate", "spawn", "away", "--cloud", "--work-item", id, "--brief-file", "away/outside"); err == nil || !strings.Contains(err.Error(), "repository") {
		t.Errorf("a linked folder outside = %v", err)
	}
	mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id, "--brief-file", "allowed")
	mustCLI(t, "delegate", "wait", "remote", "--timeout", "10s")
	for _, file := range []string{outside, "escape"} {
		_, err := runCLI(t, "delegate", "send", "remote", "--file", file)
		if err == nil || !strings.Contains(err.Error(), "repository") {
			t.Errorf("send %v", err)
		}
	}
}

func TestCloudStopReleases(t *testing.T) {
	_, root, id := cloudFixture(t)
	proveFixture(t, root)
	mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	mustCLI(t, "delegate", "wait", "remote", "--timeout", "10s")
	out := mustCLI(t, "delegate", "stop", "remote")
	if !strings.Contains(out, "thread-1") || !strings.Contains(out, "by hand") {
		t.Fatal(out)
	}
	if out = mustCLI(t, "delegate", "list", "--json"); strings.Contains(out, "remote") {
		t.Fatal(out)
	}
	mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	mustCLI(t, "delegate", "wait", "remote", "--timeout", "10s")
}

func TestCloudCIWithoutPR(t *testing.T) {
	p, root, id := cloudFixture(t)
	proveFixture(t, root)
	out := mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	mustCLI(t, "delegate", "wait", "remote", "--timeout", "10s")
	sha := publishCloudWork(t, p, out)
	t.Setenv("TEST_HEAD", sha)
	if err := os.WriteFile(filepath.Join(p.base, "gh"), []byte(`#!/bin/sh
case "$*" in
 *"/commits/$TEST_HEAD/check-runs"*) echo '{"check_runs":[{"name":"unit","conclusion":"failure","status":"completed"}]}' ;;
 *) echo '[]';;
esac`), 0700); err != nil {
		t.Fatal(err)
	}
	out = mustCLI(t, "delegate", "result", "remote")
	var got struct {
		CI struct{ Counts struct{ Fail int } }
	}
	if json.Unmarshal([]byte(out), &got) != nil || got.CI.Counts.Fail != 1 || !strings.Contains(out, "unit") {
		t.Fatal(out)
	}
}

func TestCloudListLeavesReport(t *testing.T) {
	p, root, id := cloudFixture(t)
	dir := filepath.Join(root, ".wipnote")
	d, _, err := delegateSessionDeps(dir)
	if err != nil {
		t.Fatal(err)
	}
	row, err := d.Ledger.Open(delegationledger.Record{Mode: "cloud", Name: "reader", Harness: "claude", WorkItem: id})
	if err != nil {
		t.Fatal(err)
	}
	run, err := d.Store.CreateRun(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	sha := extGit(t, p.code, "rev-parse", "HEAD")
	data := fmt.Sprintf(`{"state":"started","session_id":"session_x","url":"https://claude.ai/code/session_x","branch":"main","commit":"%s"}`, sha)
	if err = run.WriteFile("cloud.json", []byte(data)); err != nil {
		t.Fatal(err)
	}
	branch := "delegate/" + row.ID + "-result"
	p.write(t, "result.md", "done")
	extGit(t, p.code, "add", "result.md")
	extGit(t, p.code, "commit", "-qm", "report")
	extGit(t, p.code, "push", "origin", "HEAD:refs/heads/"+branch)
	extGit(t, p.code, "update-ref", "-d", "refs/remotes/origin/"+branch)
	mustCLI(t, "delegate", "list", "--json")
	mustCLI(t, "delegate", "wait", "reader", "--timeout", "5s")
	if extGit(t, p.code, "ls-remote", "origin", "refs/heads/"+branch) == "" || extGit(t, p.code, "branch", "-r", "--list", "origin/"+branch) != "" {
		t.Fatal("list or wait consumed report")
	}
	if out := mustCLI(t, "delegate", "result", "reader"); !strings.Contains(out, "done") {
		t.Fatal(out)
	}
	if extGit(t, p.code, "ls-remote", "origin", "refs/heads/"+branch) != "" {
		t.Fatal("result left report")
	}
}

func TestCloudProbe(t *testing.T) {
	p, root, id := cloudFixture(t)
	path := proveFixture(t, root)
	if err := os.Remove(filepath.Join(filepath.Dir(path), "cloud-proof-codex.json")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROBE_HASH", fmt.Sprintf("%x", sha256.Sum256(data)))
	orig, err := os.ReadFile(filepath.Join(p.base, "codex"))
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(string(orig), `case "$*" in`, `case "$*" in
 *"Cloud probe"*) printf '%s\n' '{"type":"thread.started","thread_id":"probe"}' '{"type":"item.completed","item":{"type":"agent_message","text":"{\"hash\":\"'$PROBE_HASH'\",\"passed\":true}"}}' '{"type":"turn.completed"}'; exit;;`, 1)
	if err = os.WriteFile(filepath.Join(p.base, "codex"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	mustCLI(t, "cloud", "probe", "--harness", "codex")
	mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	mustCLI(t, "delegate", "wait", "remote", "--timeout", "10s")
}

func TestCloudClosedSend(t *testing.T) {
	_, root, id := cloudFixture(t)
	proveFixture(t, root)
	mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
	mustCLI(t, "delegate", "wait", "remote", "--timeout", "10s")
	mustCLI(t, "delegate", "result", "remote")
	mustCLI(t, "delegate", "stop", "remote")
	if _, err := runCLI(t, "delegate", "send", "remote", "again"); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatal(err)
	}
}
