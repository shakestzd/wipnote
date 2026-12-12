package usage

import (
	"os/exec"
	"strings"
	"testing"
)

func TestShouldClip(t *testing.T) {
	cases := []struct {
		cmd  string
		want bool
		why  string
	}{
		{"go test ./...", true, "noisy test runner"},
		{"go build ./... && go vet ./... && go test ./...", true, "chain of noisy commands"},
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
