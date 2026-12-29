package target

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
	"github.com/shakestzd/wipnote/internal/cloudenv/needs"
)

// sandbox is a temporary home whose first PATH folder holds fake commands.
type sandbox struct{ home, bin, work string }

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	root := t.TempDir()
	s := sandbox{home: filepath.Join(root, "home"), bin: filepath.Join(root, "bin"), work: filepath.Join(root, "work")}
	for _, dir := range []string{s.home, s.bin, s.work} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// fake puts a command on PATH that logs its folder, one variable and its
// arguments, then runs body.
func (s sandbox) fake(t *testing.T, name, body string) {
	t.Helper()
	script := "#!/bin/bash\necho \"" + name + "|${PWD##*/}|${GOTMPDIR:-unset}|$*\" >>\"$HOME/calls\"\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(s.bin, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// run executes the generated script and returns its output and exit code.
func (s sandbox) run(t *testing.T, script string) (string, int) {
	t.Helper()
	file := filepath.Join(s.home, SetupFile)
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", file)
	cmd.Dir = s.home
	cmd.Env = []string{"HOME=" + s.home, "PATH=" + s.bin + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil && cmd.ProcessState == nil {
		t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func (s sandbox) read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// own is this repository's definition, with its folder variable in the sandbox.
func own(s sandbox) definition.Definition {
	d, _ := definition.Derive(needs.Needs{
		Name:      "wipnote",
		CloneURL:  "https://github.com/shakestzd/wipnote",
		Go:        []needs.GoModule{{Dir: "."}, {Dir: "core"}},
		Packages:  []string{"shellcheck"},
		Variables: []needs.Variable{{Name: "GOTMPDIR", Value: filepath.Join(s.work, "wipnote-test"), Folder: true}},
	})
	return d
}

// fakeClone makes the checkout that the real clone would.
const fakeClone = `dest="${@: -1}"; mkdir -p "$dest/core" "$dest/scripts"
echo 'echo "installer bin=$WIPNOTE_BIN_DIR strict=$WIPNOTE_SETUP_STRICT version=${WIPNOTE_VERSION:-pinned}" >>"$HOME/calls"' >"$dest/scripts/cloud-env-setup.sh"`

var seconds = regexp.MustCompile(`seconds=\d+`)

func TestSetupScriptRunsEveryStepAndReportsTheFailedOne(t *testing.T) {
	s := newSandbox(t)
	s.fake(t, "apt-get", "echo no such package >&2; exit 100")
	s.fake(t, "git", fakeClone)
	s.fake(t, "go", "")

	out, code := s.run(t, SetupScript(own(s), s.work))
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	report := s.read(t, s.work, "wipnote-cloud-setup.txt")
	want := `gotmpdir rc=0 seconds=N
apt rc=100 seconds=N
clone rc=0 seconds=N
go-mod-root rc=0 seconds=N
go-mod-core rc=0 seconds=N
wipnote rc=0 seconds=N
total seconds=N
`
	if got := seconds.ReplaceAllString(report, "seconds=N"); got != want {
		t.Errorf("report:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(out, report) {
		t.Errorf("the output does not hold the report:\n%s", out)
	}
	tmp := filepath.Join(s.work, "wipnote-test")
	calls := s.read(t, s.home, "calls")
	for _, line := range []string{
		"|" + tmp + "|update -qq\n",
		"go|wipnote-cloud-checkout|" + tmp + "|mod download\n",
		"go|core|" + tmp + "|mod download\n",
		"installer bin=/usr/local/bin strict=1 version=pinned\n",
	} {
		if !strings.Contains(calls, line) {
			t.Errorf("calls are missing %q:\n%s", line, calls)
		}
	}
	if info, err := os.Stat(tmp); err != nil || !info.IsDir() {
		t.Errorf("GOTMPDIR's folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.work, "wipnote-cloud-checkout")); !os.IsNotExist(err) {
		t.Errorf("the checkout is still there: %v", err)
	}
	if log := s.read(t, s.work, "wipnote-setup-apt.log"); !strings.Contains(log, "no such package") {
		t.Errorf("the apt log = %q", log)
	}
}

func TestSetupScriptExitsZeroWithoutACheckout(t *testing.T) {
	s := newSandbox(t)
	for _, name := range []string{"apt-get", "go"} {
		s.fake(t, name, "")
	}
	s.fake(t, "git", "exit 128")
	out, code := s.run(t, SetupScript(own(s), s.work))
	if code != 0 || !strings.Contains(out, "clone rc=128") || !strings.Contains(out, "go-mod-core rc=1 ") || !strings.Contains(out, "wipnote rc=1 ") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if calls := s.read(t, s.home, "calls"); strings.Contains(calls, "go|") {
		t.Errorf("go ran outside a checkout:\n%s", calls)
	}
}

// A step that hangs, waits for input, fails inside a pipe or is not valid
// shell stops neither the script nor the steps after it.
func TestSetupScriptSurvivesABadStep(t *testing.T) {
	s := newSandbox(t)
	d := definition.Definition{Name: "app", Steps: []definition.Command{
		{Name: "hang", Run: "trap '' TERM; while :; do sleep 0.2; done"},
		{Name: "input", Run: "read -r answer"},
		{Name: "pipe", Run: "false | cat"},
		{Name: "syntax", Run: "if ' (("},
		{Name: "quote", Run: `echo "it's $((40 + 2))"`},
	}}
	script := SetupScript(d, s.work)
	limit := strings.NewReplacer("STEP_LIMIT=120", "STEP_LIMIT=1", "--kill-after=10", "--kill-after=1").Replace(script)
	if limit == script {
		t.Fatal("the script has no step limit to shorten")
	}
	out, code := s.run(t, limit)
	for _, want := range []string{"hang rc=137 ", "input rc=1 ", "pipe rc=1 ", "syntax rc=2 ", "quote rc=0 "} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 0 {
		t.Errorf("exit %d", code)
	}
	if t.Failed() {
		t.Log(out)
	}
	if log := s.read(t, s.work, "wipnote-setup-quote.log"); log != "it's 42\n" {
		t.Errorf("log = %q", log)
	}
}

func TestSetupScriptPassesShellcheck(t *testing.T) {
	path, err := exec.LookPath("shellcheck")
	if err != nil {
		t.Skip("shellcheck is not installed")
	}
	s := newSandbox(t)
	other, _ := definition.Derive(needs.Needs{Name: "app"})
	other.Variables["NOTE"] = "it's"
	for _, d := range []definition.Definition{own(s), other} {
		cmd := exec.Command(path, "-")
		cmd.Stdin = strings.NewReader(SetupScript(d, WorkDir))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", d.Name, err, out)
		}
	}
}

func TestVariablesAreOneLineEach(t *testing.T) {
	d := definition.Definition{Variables: map[string]string{"B": "plain /x=1", "A": "a # b", "C": "it's # x", "D": "", "E": `say "hi"`}}
	want := "A='a # b'\nB=plain /x=1\nC=\"it's # x\"\nD=\nE='say \"hi\"'\n"
	if got := Variables(d); got != want {
		t.Errorf("got:\n%swant:\n%s", got, want)
	}
}
