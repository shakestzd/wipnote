package render

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// Recorded exec events with the paths and command payload replaced.
const toolEvent = `{"type":"item.completed","item":{"id":"item_8","type":"tool_call","tool":"exec"}}`
const messageEvent = `{"type":"item.completed","item":{"id":"item_7","type":"agent_message","text":"Checking the files.","phase":"commentary"}}` + "\n"

func execution(command, output string, exit int) string {
	cmd, _ := json.Marshal(command)
	body, _ := json.Marshal(output)
	return fmt.Sprintf(`{"type":"item.completed","item":{"id":"item_9","type":"command_execution","command":%s,"aggregated_output":%s,"exit_code":%d,"status":"completed"}}`+"\n", cmd, body, exit)
}

func TestPaneTool(t *testing.T) {
	raw := toolEvent + "\n" + `{"type":"item.completed","item":{"id":"x","type":"other_tool"}}` + "\n"
	out := Codex([]byte(raw))
	for _, s := range []string{out.CleanLog, out.CleanMD, replayPane(t, 80, raw, "codex")} {
		if !strings.Contains(s, "tool_call") || !strings.Contains(s, "other_tool") {
			t.Errorf("tools: %q", s)
		}
	}
}

func replayPane(t *testing.T, width int, raw, kind string) string {
	t.Helper()
	rf := newRun(t)
	write(t, rf, runstore.FileJob, `{"kind":"`+kind+`","argv":["agent","--model","small"]}`)
	write(t, rf, runstore.FileRawLog, raw)
	write(t, rf, runstore.FileLabel, "Check\x1b[31m files")
	start := time.Unix(100, 0)
	if err := rf.WriteStart(start); err != nil {
		t.Fatal(err)
	}
	write(t, rf, runstore.FileLastMD, "All done.")
	if err := rf.Finish(0, start.Add(134*time.Second)); err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := View(context.Background(), rf, f, ViewOptions{Width: func() int { return width }}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPaneReplay(t *testing.T) {
	raw := messageEvent
	for _, cmd := range []string{"/bin/zsh -lc 'cat src/a.go'", "cat b.go c.go", "rg alpha", "grep beta file", "cat x && deploy", "cat x > y", "rg --pre run query"} {
		raw += execution(cmd, "", 0)
	}
	got := replayPane(t, 80, raw, "codex")
	for _, s := range []string{"Check files", "● finished", "codex · small · 7 steps · 2m14s", "Checking the files.\n\n✓ $ cat src/a.go", "✓ $ cat b.go c.go", "✓ $ rg alpha", "✓ $ grep beta file", "✓ $ cat x && deploy", "✓ $ cat x > y", "✓ $ rg --pre run query", "finished in 2m14s", "--- answer ---\nAll done."} {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q", s)
		}
	}
	if strings.ContainsAny(got, "\x1b\r") || strings.Contains(got, "Assistant") || strings.Count(got, "✓") != 7 || strings.Contains(got, "0s") || strings.Count(got, "\n\n✓ $") != 1 {
		t.Errorf("unexpected replay:\n%s", got)
	}
}

func TestPaneWidth(t *testing.T) {
	for _, width := range []int{60, 80, 120} {
		got := replayPane(t, width, execution("go test "+strings.Repeat("界", 100), "", 0), "codex")
		var steps int
		for _, line := range strings.Split(got, "\n") {
			if strings.HasPrefix(line, "✓ $ go test ") {
				steps++
			}
			if ansi.StringWidth(line) > width {
				t.Errorf("%d: %s", width, line)
			}
		}
		if steps != 1 || (width == 60) != strings.Contains(got, "… 46 more characters") {
			t.Errorf("%d: %q", width, got)
		}
	}
}

func TestPaneFailure(t *testing.T) {
	got := replayPane(t, 80, execution("go test", "discard\na\nb\nc\nd\ne\nf\ng\nlast\n", 1), "codex")
	if !strings.Contains(got, "✗ $ go test\n    a\n    b\n    c\n    d\n    e\n    f\n    g\n    last") || strings.Contains(got, "discard") {
		t.Error(got)
	}
}

func TestPaneStreams(t *testing.T) {
	raw, err := os.ReadFile("testdata/claude/claude.stream.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	got := replayPane(t, 80, string(raw), "claude-print")
	if !strings.Contains(got, "• Read 1 file") || !strings.Contains(got, "tsconfig.json") || !strings.Contains(got, "claude ·") {
		t.Error(got)
	}
	got = replayPane(t, 80, "Inspecting files\n", "antigravity-print")
	if !strings.Contains(got, "Inspecting files") || !strings.Contains(got, "antigravity ·") {
		t.Error(got)
	}
}

type paneTerminal struct {
	lockedBuffer
	cols atomic.Int32
}

func (p *paneTerminal) paneSize() (int, int) { return int(p.cols.Load()), 12 }

func TestPaneLive(t *testing.T) {
	rf := newRun(t)
	if err := rf.WriteStart(time.Now().Add(-134 * time.Second)); err != nil {
		t.Fatal(err)
	}
	write(t, rf, runstore.FileRawLog, messageEvent+execution("go build", "", 0))
	var term paneTerminal
	term.cols.Store(80)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- View(ctx, rf, &term, ViewOptions{Poll: 10 * time.Millisecond}) }()
	waitFor(t, "first status", func() bool { return strings.Contains(term.String(), "● running") })
	write(t, rf, runstore.FileRawLog, messageEvent+execution("go build", "", 0)+startedVet)
	waitFor(t, "live header and command", func() bool {
		return strings.Contains(term.String(), "◐ $ go vet ./...") && strings.Contains(term.String(), "● running") && strings.Contains(term.String(), "2m")
	})
	term.cols.Store(60)
	waitFor(t, "resized elapsed line", func() bool {
		for _, line := range strings.Split(strings.ReplaceAll(term.String(), "\x1b[J", "\n"), "\n") {
			if strings.Contains(line, "◐ $ go vet") && ansi.StringWidth(line) == 60 && !strings.HasSuffix(line, " 0s") && strings.HasSuffix(line, "s") {
				return true
			}
		}
		return false
	})
	cancel()
	if err := <-done; err != context.Canceled || strings.Contains(term.String(), "\x1b[?1049") || strings.Contains(term.String(), "\x1b[2J") || strings.Count(term.String(), "Checking the files.") != 1 || strings.Count(term.String(), "✓ $ go build") != 1 || strings.Count(term.String(), "Delegation run") != 1 || !strings.Contains(term.String(), "● running · 2 steps · 2m") || !strings.HasSuffix(term.String(), "\x1b[J") {
		t.Errorf("%v %q", err, term.String())
	}
}

func TestPaneLegacy(t *testing.T) {
	got := runAnswer(t, false, "### Assistant\n\nHello\n\n**tool_call**\n\n<!-- fold closed: Bash: cat x · exit 0 · 1 line -->\n<!-- /fold -->\n", "done")
	if !strings.Contains(got, "Hello") || !strings.Contains(got, "✓ $ cat x") || strings.Contains(got, "Assistant") || !strings.Contains(got, "tool_call") {
		t.Error(got)
	}
}

func TestPaneAnswerOnce(t *testing.T) {
	got := replayPane(t, 80, strings.Replace(messageEvent, "Checking the files.", "All done.", 1)+execution("cat a b", "", 0), "codex")
	if strings.Count(got, "All done.") != 1 || !strings.Contains(got, "✓ $ cat a b") {
		t.Error(got)
	}
}

func TestPaneUnknown(t *testing.T) {
	raw := execution("cat 'a && b'", "", 0) + execution("cat x | sh", "", 0) + execution("cat $(work)", "", 0) + execution("cat a && rg x", "", 0)
	got := replayPane(t, 80, raw, "codex")
	for _, s := range []string{"✓ $ cat 'a && b'", "✓ $ cat x | sh", "✓ $ cat $(work)", "✓ $ cat a && rg x"} {
		if !strings.Contains(got, s) {
			t.Error(got)
		}
	}
}

func TestPaneChains(t *testing.T) {
	raw := execution("cat -n a.go && cat -n b.go", "", 0) + execution("rg -n 'one|two' x && rg -n three y", "", 0) + execution("p="+strings.Repeat("a", 100)+"; sed -n '3,4p' $p; cat a | head", "", 0) + execution("go test && go vet", "bad", 1)
	got := replayPane(t, 60, raw, "codex")
	for _, want := range []string{"✓ $ cat -n a.go && cat -n b.go", "✓ $ rg -n 'one|two' x && rg -n three y", "✗ $ go test && go vet"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s\n%s", want, got)
		}
	}
}

func TestPaneInterruptedReplay(t *testing.T) {
	got := replayPane(t, 80, `{"type":"item.started","item":{"id":"item_9","type":"command_execution","command":"go vet ./...","status":"in_progress"}}`+"\n", "codex")
	if !strings.Contains(got, "go vet ./...") || strings.Contains(got, "◐") || strings.Contains(got, "0s") || strings.Contains(got, "1 steps") {
		t.Error(got)
	}
}

func TestPaneToolPayload(t *testing.T) {
	raw := toolEvent + "\n" + `{"type":"item.completed","item":{"type":"tool_call","tool":"lookup","server":"docs","path":"private","arguments":{"query":"private"}}}
{"type":"item.completed","item":{"type":"collab_tool_call","tool":"spawn_agent","prompt":"private"}}
{"type":"item.completed","item":{"type":"tool_call","server":"local"}}
{"type":"item.completed","item":{"type":"collab_tool_call","arguments":"private"}}
`
	got := replayPane(t, 80, raw, "codex")
	for _, want := range []string{"• tool_call exec", "• tool_call docs lookup", "• collab_tool_call spawn_agent", "• tool_call local", "• collab_tool_call\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "private") {
		t.Error(got)
	}
}

func TestPanePlainWrap(t *testing.T) {
	got := replayPane(t, 60, strings.Replace(messageEvent, "Checking the files.", strings.Repeat("Checking the files. ", 8), 1), "codex")
	for _, line := range strings.Split(got, "\n") {
		if ansi.StringWidth(line) > 60 {
			t.Fatal(line)
		}
	}
}

func TestPaneRecordedDuration(t *testing.T) {
	raw := strings.Replace(execution("go vet ./...", "", 0), `"exit_code":0`, `"exit_code":0,"duration_ms":400`, 1)
	got := replayPane(t, 60, raw, "codex")
	if !strings.Contains(got, "0.4s\n") {
		t.Error(got)
	}
}

func TestPaneClaudeLongCommand(t *testing.T) {
	cmd := "cat " + strings.Repeat("a", 115) + " && deploy"
	raw := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"` + cmd + `"}}]}}
{"type":"user","message":{"content":[{"tool_use_id":"toolu_1","type":"tool_result","content":"ok"}]}}
`
	got := replayPane(t, 80, raw, "claude-print")
	if !strings.Contains(got, "deploy") || strings.Contains(got, " +1") {
		t.Error(got)
	}
}

func TestPaneLiveChain(t *testing.T) {
	rf := newRun(t)
	write(t, rf, runstore.FileRawLog, `{"type":"item.started","item":{"id":"item_9","type":"command_execution","command":"go test && go vet","status":"in_progress"}}`+"\n")
	var term paneTerminal
	term.cols.Store(60)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- View(ctx, rf, &term, ViewOptions{Poll: 10 * time.Millisecond}) }()
	waitFor(t, "first frame", func() bool { return strings.Contains(term.String(), "◐") })
	write(t, rf, runstore.FileRawLog, `{"type":"item.started","item":{"id":"item_9","type":"command_execution","command":"go test && go vet","status":"in_progress"}}`+"\n"+execution("go test && go vet", "", 0))
	finishRun(t, rf, "done", "input 3")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(term.String(), "◐ $ go test && go vet") || !strings.Contains(term.String(), "✓ $ go test && go vet") {
		t.Error(term.String())
	}
}

func TestPaneDefaultFileWidth(t *testing.T) {
	rf := newRun(t)
	write(t, rf, runstore.FileRawLog, execution("go test "+strings.Repeat("x", 180), "", 0))
	finishRun(t, rf, "done", "")
	var out strings.Builder
	if err := View(context.Background(), rf, &out, ViewOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "✓") && ansi.StringWidth(line) > 80 {
			t.Error(line)
		}
	}
}

func TestPaneLongTarget(t *testing.T) {
	raw := structuredRead(strings.Repeat("q", 100))
	got := replayPane(t, 60, raw, "codex")
	if !strings.Contains(got, "qqq") || !strings.Contains(got, "…") {
		t.Error(got)
	}
}

func TestPaneFallbackBoundaries(t *testing.T) {
	got := runAnswer(t, false, "<!-- fold closed: Bash: cat x · exit 0 · 1 line -->\n<!-- /fold -->\n\n<!-- fold closed: Bash: cat y · exit 0 · 1 line -->\n<!-- /fold -->\n", "done")
	if !strings.Contains(got, "✓ $ cat x\n✓ $ cat y") {
		t.Error(got)
	}
}

const startedVet = `{"type":"item.started","item":{"id":"item_9","type":"command_execution","command":"go vet ./...","aggregated_output":"","exit_code":null,"status":"in_progress"}}` + "\n"

func TestPaneScrollback(t *testing.T) {
	rf := newRun(t)
	raw := messageEvent + structuredRead("a")
	write(t, rf, runstore.FileRawLog, raw)
	var term paneTerminal
	term.cols.Store(80)
	done := make(chan error, 1)
	go func() { done <- View(context.Background(), rf, &term, ViewOptions{Poll: 10 * time.Millisecond}) }()
	waitFor(t, "open group", func() bool { return strings.Contains(term.String(), "Read 1 file") })
	write(t, rf, runstore.FileRawLog, raw+structuredRead("b")+execution("go test", "", 0))
	waitFor(t, "closed group", func() bool { return strings.Contains(term.String(), "Read 2 files") })
	finishRun(t, rf, "done", "input 3")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := term.String()
	for _, once := range []string{"Checking the files.", "Read 2 files", "✓ $ go test", "--- answer ---", "Delegation run"} {
		if strings.Count(got, once) != 1 {
			t.Errorf("%q repeated in %q", once, got)
		}
	}
	if strings.Contains(got, "1049") || !strings.Contains(got, "\x1b[J") {
		t.Error(got)
	}
}

func structuredRead(path string) string {
	return structuredTool("Read", "file_path", path)
}

func structuredTool(name, key, value string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"r","name":%q,"input":{%q:%q}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"r","content":"ok"}]}}
`, name, key, value)
}
