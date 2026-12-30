package cloud

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shakestzd/wipnote/core/testenv"
)

// shared is what every test uses and none changes, so that tests can run in
// parallel: one home, one git config, one claude on the PATH and one repository
// to copy. Each test has a repository name of its own.
var shared struct {
	github, claude, template string
	repos                    atomic.Int64
}

func TestMain(m *testing.M) {
	testenv.ClearAmbientSession()
	dir, err := os.MkdirTemp("", "cloud-test")
	if err == nil {
		err = makeShared(dir)
	}
	if err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func makeShared(dir string) error {
	shared.github, shared.claude, shared.template = filepath.Join(dir, "github"), filepath.Join(dir, "claude"), filepath.Join(dir, "template")
	home, bin := filepath.Join(dir, "home"), filepath.Join(dir, "bin")
	for _, d := range []string{home, bin, shared.github, shared.claude, shared.template} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return err
		}
	}
	// Keep Git from creating or removing lock files while tests copy the template.
	config := "[user]\n\tname = Test\n\temail = test@example.com\n[init]\n\tdefaultBranch = main\n" +
		"[maintenance]\n\tauto = false\n[gc]\n\tauto = 0\n" +
		"[url \"" + shared.github + "/\"]\n\tinsteadOf = https://github.com/acme/\n\tinsteadOf = git@github.com:Acme/\n"
	script := strings.ReplaceAll(fakeClaude, "SHARED", shared.claude)
	err := errors.Join(
		os.WriteFile(filepath.Join(home, "gitconfig"), []byte(config), 0o600),
		os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700),
		os.Setenv("HOME", home),
		os.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig")),
		os.Setenv("GIT_CONFIG_NOSYSTEM", "1"),
		os.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH")),
	)
	if err != nil {
		return err
	}
	out, err := exec.Command("sh", "-ec", `cd "$1"; git init -q --template= --bare app.git; git init -q --template= app; cd app
echo base.txt >base.txt; git add .; git commit -qm base; git push -q ../app.git main`, "sh", shared.template).CombinedOutput()
	if err != nil {
		return fmt.Errorf("template: %w: %s", err, out)
	}
	return nil
}

// testRepo is a project with a local bare repository in GitHub's place. The
// shared git config sends its url there.
type testRepo struct {
	t                          *testing.T
	project, github, name, url string
}

// newTestRepo gives the test a project whose main branch is pushed.
func newTestRepo(t *testing.T) testRepo {
	t.Helper()
	name := fmt.Sprintf("app-%d", shared.repos.Add(1))
	r := testRepo{t: t, name: name, project: filepath.Join(t.TempDir(), "app"),
		github: filepath.Join(shared.github, name+".git"), url: "https://github.com/acme/" + name + ".git"}
	err := errors.Join(
		os.CopyFS(r.github, os.DirFS(filepath.Join(shared.template, "app.git"))),
		os.CopyFS(r.project, os.DirFS(filepath.Join(shared.template, "app"))),
	)
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, r.project, "remote", "add", "origin", r.url)
	runGit(t, r.project, "fetch", "-q")
	return r
}

func (r testRepo) commit(name string) string {
	r.t.Helper()
	writeTestFile(r.t, filepath.Join(r.project, name), name+"\n")
	runGit(r.t, r.project, "add", name)
	runGit(r.t, r.project, "commit", "-qm", "add "+name)
	return runGit(r.t, r.project, "rev-parse", "HEAD")
}

func (r testRepo) commitAll() {
	r.t.Helper()
	runGit(r.t, r.project, "add", "-A")
	runGit(r.t, r.project, "commit", "-qm", "change")
}

func (r testRepo) push(branch string) { runGit(r.t, r.project, "push", "-q", "-f", "origin", branch) }

// branch cuts a branch from main with one commit of its own.
func (r testRepo) branch(name string) string {
	r.t.Helper()
	runGit(r.t, r.project, "checkout", "-q", "-b", name, "main")
	return r.commit(strings.ReplaceAll(name, "/", "-") + ".txt")
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeTestFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeClaude is a claude that logs its folder, branch and arguments, then runs
// the body for a start. A follow-up answers as the real one does. All tests share
// it: the files of a test are in a folder with the name of its repository.
const fakeClaude = `#!/bin/sh
if [ "$1" = --version ]; then echo "2.1.358 (Claude Code)"; exit 0; fi
here="SHARED/$(basename "$(git config remote.origin.url)" .git)"
if [ "$1" = -p ]; then
  printf '%s\n' "$2" >"$here/message"; echo "$4" >"$here/target"
  if [ -n "$(cat)" ]; then echo "stdin is open"; exit 1; fi
  . "$here/reply"
  exit
fi
[ "$1" = --cloud ] || exit 9
branch=$(git branch --show-current)
printf '%s' "$2" >"$here/brief"
created() {
  printf 'Created cloud session: Fix it\nView: https://claude.ai/code/session_%s?from=cli&m=0\nResume with: claude --teleport session_%s\n' "$1" "$1"
}
# Closing the pane kills the whole process group, including this script.
# The folder check is a fallback in case the test removes the folder first.
untilAnswered() { while [ ! -e "$here/answered" ]; do [ -e "$here" ] || exit 1; sleep 0.02; done; }
. "$here/start"
`
