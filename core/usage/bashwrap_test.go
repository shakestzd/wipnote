package usage

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// wipnote:size-ok: one table of cases; splitting it would scatter the wrapper's rules.
func TestShouldClip(t *testing.T) {
	cases := []struct {
		cmd  string
		want bool
		why  string
	}{
		{"go test ./...", true, "noisy test runner"},
		{"go build ./... && go vet ./... && go test ./...", true, "chain of noisy commands"},
		{"go test ./... && rm -rf build", false, "a segment off the list would hide from deny rules"},
		{"go build ./... && git push --force origin main", false, "a segment off the list would hide from deny rules"},
		{"go test ./... ; echo done", false, "every segment must be on the list"},
		{"go test $(go list ./... | grep -v x)", false, "command substitution"},
		{"(go test ./...)", false, "subshell"},
		{"go test ./... ;", false, "empty segment"},
		{"CGO_ENABLED=0 go test ./core/...", true, "env assignment prefix"},
		{"git log", true, "unbounded git log"},
		{"git diff main", true, "unbounded git diff"},
		{"find . -name '*.go'", true, "find"},
		{"grep -rn TODO .", true, "recursive grep"},
		{"npm test 2>&1", true, "stderr merge is not a redirect"},
		{"ls", false, "not on the list"},
		{"echo hi", false, "not on the list"},
		{"git status", false, "not on the list"},
		{"go test ./... | tail -50", false, "piped: already bounded"},
		{"git log | head", false, "piped"},
		{"git log -n 5", false, "bounded by -n"},
		{"git log -5", false, "bounded by -N"},
		{"git log --max-count=3", false, "bounded by --max-count"},
		{"git diff --stat", false, "bounded by --stat"},
		{"go test -q ./...", false, "quiet"},
		{"npm run test -- --watch", false, "watch mode is long-running"},
		{"docker logs -f web", false, "follow is long-running"},
		{"pytest -i", false, "interactive"},
		{"go test ./... &", false, "backgrounded"},
		{"go test ./... > out.txt", false, "redirected to a file"},
		{"cat <<EOF\nhi\nEOF", false, "heredoc"},
		{"cd core && go test ./...", false, "cd changes the shell's state"},
		{"export X=1; go test ./...", false, "export changes the shell's state"},
		{"source env.sh && make", false, "source changes the shell's state"},
		{"wipnote clip -- 'go test ./...'", false, "already wrapped"},
		{"go list -json ./...", false, "machine-readable output"},
		{"git log --porcelain", false, "machine-readable output"},
		{"cat `ls`", false, "backticks"},
		{"", false, "empty"},
	}
	for _, c := range cases {
		_, got := ShouldClip(c.cmd, DefaultClipCommands)
		if got != c.want {
			t.Errorf("ShouldClip(%q) = %v, want %v (%s)", c.cmd, got, c.want, c.why)
		}
	}
}

func TestShouldClip_ReportsMatchedPrefix(t *testing.T) {
	p, ok := ShouldClip("go test -run X ./core/usage", DefaultClipCommands)
	if !ok || p != "go test" {
		t.Errorf("prefix = %q, %v", p, ok)
	}
	if _, ok := ShouldClip("gotest ./...", []string{"go"}); ok {
		t.Error("a prefix must match whole words")
	}
}

func TestWrapCommand_QuotesSoTheShellRunsTheOriginal(t *testing.T) {
	cmd := `grep -rn "it's" .`
	wrapped := WrapCommand(cmd)
	if !strings.HasPrefix(wrapped, ClipMarker+" ") {
		t.Fatalf("wrapped = %q", wrapped)
	}
	// The quoted word must come back as exactly the original command.
	out, err := exec.Command("sh", "-c", "printf %s "+strings.TrimPrefix(wrapped, ClipMarker+" ")).Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != cmd {
		t.Errorf("round trip = %q, want %q", out, cmd)
	}
}

func TestBashGuardRules_Covers(t *testing.T) {
	var r BashGuardRules
	for _, rule := range []string{"Bash(git push:*)", "Bash(rm -rf*)", "Read(./secrets/**)", "Bash(npm run deploy)"} {
		r.add(rule)
	}
	cases := []struct {
		cmd  string
		want bool
	}{
		{"go test ./...", false},
		{"git log", false},
		{"git push origin main", true},
		{"go build ./... && git push", true},
		{"rm -rf build", true},
		{"npm run deploy", true},
		{"FOO=1 git push", true},
	}
	for _, c := range cases {
		if got := r.Covers(c.cmd); got != c.want {
			t.Errorf("Covers(%q) = %v, want %v", c.cmd, got, c.want)
		}
	}
	for _, all := range []string{"Bash", "Bash(*)", "Bash(* --force)"} {
		var a BashGuardRules
		a.add(all)
		if !a.Covers("go test ./...") {
			t.Errorf("%s should cover every command", all)
		}
	}
}

func TestLoadBashGuardRules_ReadsProjectSettings(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	orig := ManagedSettingsPath
	ManagedSettingsPath = ""
	t.Cleanup(func() { ManagedSettingsPath = orig })
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"),
		[]byte(`{"permissions":{"ask":["Bash(go test:*)"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !LoadBashGuardRules(dir).Covers("go test ./...") {
		t.Error("ask rule in settings.local.json not honoured")
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(`{not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !LoadBashGuardRules(dir).All {
		t.Error("an unreadable settings file must stop all wrapping")
	}
}

// With an app-owned store, projectDir is the shadow root; the rules live in
// the checkout it points at.
func TestLoadBashGuardRules_FollowsShadowStoreToCheckout(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	orig := ManagedSettingsPath
	ManagedSettingsPath = ""
	t.Cleanup(func() { ManagedSettingsPath = orig })
	checkout, shadow := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".claude", "settings.json"),
		[]byte(`{"permissions":{"deny":["Bash(git diff:*)"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	pf := `{"kind":"wipnote-external-store","code_root":"` + checkout + `"}`
	if err := os.WriteFile(filepath.Join(shadow, "project.json"), []byte(pf), 0o644); err != nil {
		t.Fatal(err)
	}
	if !LoadBashGuardRules(shadow).Covers("git diff main") {
		t.Error("deny rule in the checkout not found through the shadow store")
	}
}
