package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/workitem"
)

// fakeGH is a gh with at most one pull request: $FAKE_GH holds its state
// (absent, draft or ready) and base, and its head is origin's branch. It logs
// each call, fails for one that the commands must not make, and runs
// $FAKE_GH/after-ready when the pull request is marked ready. $FAKE_GH/open is
// the list of all open pull requests, and $FAKE_GH/pulls what it says about the
// pull requests with a commit; without its file such a call fails.
const fakeGH = `#!/usr/bin/env bash
echo "$*" >> "$FAKE_GH/calls"
state=$(cat "$FAKE_GH/state" 2>/dev/null)
for a in "$@"; do case "$a" in
  --body-file=*) cp "${a#--body-file=}" "$FAKE_GH/body";;
  --base=*) base="${a#--base=}";;
esac; done
if [ "$1" = api ]; then
  case "$*" in "api repos/acme/widgets/commits/"*"/pulls?per_page=100 --hostname github.example.test") ;; *) exit 9;; esac
  [ -f "$FAKE_GH/pulls" ] || { echo "HTTP 502" >&2; exit 1; }
  cat "$FAKE_GH/pulls"; exit
fi
case " $* " in *" --repo=github.example.test/acme/widgets "*) ;; *) echo "no repository: $*" >&2; exit 9;; esac
pr() {
  draft=true; [ "$state" = ready ] && draft=false
  echo "{\"number\":7,\"url\":\"https://github.com/acme/widgets/pull/7\",\"isDraft\":$draft,\"state\":\"OPEN\",\"headRefName\":\"topic\",\"headRefOid\":\"$(git --git-dir="$FAKE_ORIGIN" rev-parse topic)\",\"baseRefName\":\"$(cat "$FAKE_GH/base")\"}"
}
case "$1 $2" in
"pr list")
  case "$*" in *--head=*) ;; *) [ -f "$FAKE_GH/open" ] || { echo "HTTP 502" >&2; exit 1; }; cat "$FAKE_GH/open"; exit;; esac
  if [ -z "$state" ]; then echo '[]'; else echo "[$(pr)]"; fi;;
"pr view") pr;;
"pr create") echo draft > "$FAKE_GH/state"; echo "$base" > "$FAKE_GH/base"; echo "https://github.com/acme/widgets/pull/7";;
"pr edit") [ -z "$base" ] || exit 9;;
"pr ready")
  if [ "$4" = --undo ]; then echo draft > "$FAKE_GH/state"; else
    echo ready > "$FAKE_GH/state"
    [ -f "$FAKE_GH/after-ready" ] && . "$FAKE_GH/after-ready"
  fi; true;;
*) echo "unexpected call: $*" >&2; exit 9;;
esac
`

// fakeSSH serves the bare repository in FAKE_ORIGIN for every address, so that
// origin can have the address of a server. Its host is under .test, a name
// that never exists, so a mistake here cannot reach a real one.
const fakeSSH = `#!/usr/bin/env bash
case "${@: -1}" in
git-upload-pack*) exec git-upload-pack "$FAKE_ORIGIN";;
git-receive-pack*) exec git-receive-pack "$FAKE_ORIGIN";;
esac
exit 9
`

type prProject struct {
	t                   *testing.T
	code, store, gh, id string
	argvFile, origin    string
}

// newPRProject is a repository on the branch topic with a bare origin, a
// store with one claimed feature, a fake gh and the stub reviewers. The
// author's harness is Claude Code.
func newPRProject(t *testing.T) prProject {
	t.Helper()
	p := prProject{t: t, store: delegateRunProject(t), gh: t.TempDir(), code: filepath.Join(t.TempDir(), "code")}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0") // the environment can rewrite addresses
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.test")
	}
	bin := t.TempDir()
	for name, script := range map[string]string{"gh": fakeGH, "fake-ssh": fakeSSH} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_SSH_COMMAND", filepath.Join(bin, "fake-ssh"))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GH", p.gh)
	t.Setenv("WIPNOTE_HARNESS", "claude")
	p.argvFile = filepath.Join(t.TempDir(), "argv")
	t.Setenv("STUB_ARGV", p.argvFile)

	p.origin = filepath.Join(t.TempDir(), "origin.git")
	t.Setenv("FAKE_ORIGIN", p.origin)
	for _, args := range [][]string{{"init", "-q", "--bare", "-b", "main", p.origin}, {"init", "-q", "-b", "main", p.code}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	p.git("remote", "add", "origin", "git@github.example.test:acme/widgets.git")
	p.write("base.go", "package a\n")
	p.git("commit", "-q", "-m", "base")
	p.git("push", "-q", "origin", "main")
	p.git("fetch", "-q", "origin")
	p.git("switch", "-q", "-c", "topic")
	p.write("b.go", "package a\n\nvar one = 1\n")
	p.git("commit", "-q", "-m", "feat: add one")
	t.Chdir(p.code)
	p.claim()
	return p
}

func (p *prProject) claim() {
	p.t.Helper()
	proj, err := workitem.Open(filepath.Join(p.store, ".wipnote"), "test")
	if err != nil {
		p.t.Fatal(err)
	}
	defer proj.Close()
	n, err := proj.Features.Create("A feature")
	if err != nil {
		p.t.Fatal(err)
	}
	p.id = n.ID
	sid := hooks.EnvSessionID("")
	_, _, err = claimledger.NewStore(filepath.Join(p.store, ".wipnote")).Open(sid, claimledger.Episode{
		WorkItemID: p.id, SessionID: sid, AgentID: "__root__", StartedAt: time.Now().UTC(),
	})
	if err != nil {
		p.t.Fatal(err)
	}
}

func (p prProject) git(args ...string) string {
	p.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", p.code}, args...)...).CombinedOutput()
	if err != nil {
		p.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (p prProject) write(name, text string) {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.code, name), []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
	p.git("add", name)
}

const prBody = `## What and why
x
## Risk tier
x
## Proof it works
x
## AI involvement
x
## Where to look
x
## How to revert
x
`

// The ends of a reviewer's answer.
const (
	merge     = "\nVERDICT: merge\nBLOCKING FINDINGS: 0"
	oneBlocks = "[blocking] b.go:3 loses data\nVERDICT: merge after changes\nBLOCKING FINDINGS: 1"
)

// ready runs wipnote pr ready.
func (p prProject) ready(args ...string) (string, error) {
	p.t.Helper()
	return p.run(append([]string{"ready"}, args...)...)
}

func (p prProject) run(args ...string) (string, error) {
	p.t.Helper()
	var out bytes.Buffer
	cmd := prCmd()
	cmd.SilenceUsage = true
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// open runs wipnote pr open; answer is what the reviewer says.
func (p prProject) open(answer string, extra ...string) (string, error) {
	p.t.Helper()
	body := filepath.Join(p.t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte(prBody), 0o644); err != nil {
		p.t.Fatal(err)
	}
	p.t.Setenv("STUB_ANSWER", answer)
	return p.run(append([]string{"open", "--title", "-x Add one", "--body-file", body}, extra...)...)
}

func (p prProject) file(name string) string {
	data, _ := os.ReadFile(filepath.Join(p.gh, name))
	return string(data)
}

func (p prProject) state() string { return strings.TrimSpace(p.file("state")) }

func (p prProject) notes() []string {
	p.t.Helper()
	notes, err := readNotes(p.id)
	if err != nil {
		p.t.Fatal(err)
	}
	return texts(notes)
}

func (p prProject) amend(name, text string) {
	p.t.Helper()
	p.write(name, text)
	p.git("commit", "-q", "--amend", "--no-edit")
}
