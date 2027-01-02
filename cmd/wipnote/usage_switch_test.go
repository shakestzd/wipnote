package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
)

func TestSwitchKeep(t *testing.T) {
	dir, _ := handoffProject(t, "")
	t.Setenv("WIPNOTE_PROJECT_DIR", dir)
	t.Chdir(dir)
	t.Setenv("CLAUDE_CODE_SESSION_ID", handoffSID)
	c := usageCmd()
	var out bytes.Buffer
	c.SetOut(&out)
	c.SetArgs([]string{"keep"})
	if err := c.Execute(); err != nil || !strings.Contains(out.String(), handoffSID) {
		t.Fatalf("%v %q", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".wipnote", "sessions", handoffSID, "fresh-keep")); err != nil {
		t.Fatal(err)
	}
}

// Claude Code answers a `!` command with a turn of its own, and no hook runs
// before it. So the output itself says that a prompt shown above was taken back,
// in the words of the notice that the next prompt carries.
func TestSwitchKeepTellsTheModel(t *testing.T) {
	r := &replyRecorder{t: t}
	r.hold("ask")
	r.clear()
	r.start()
	if out := r.run(handoffSID, "", "keep"); strings.Contains(out, "taken back") {
		t.Errorf("the source never showed the model its prompt: %q", out)
	}
	_, notice, _ := strings.Cut(r.run(modFresh, "", "keep"), "\n")
	if notice = strings.TrimSpace(notice); !strings.Contains(notice, "taken back. Do not start it") {
		t.Fatalf("the turn of the command was told %q", notice)
	}
	res, err := hooks.UserPrompt(&hooks.CloudEvent{SessionID: modFresh, CWD: r.dir, Harness: hooks.HarnessClaude, Prompt: "hello"})
	if err != nil || !strings.Contains(res.AdditionalContext, notice) {
		t.Fatalf("a second wording: %+v %v", res, err)
	}
	r.hold("")
	r.ask(handoffSID, "--may-switch")
	r.clear()
	r.start()
	if out := r.run(modFresh, "", "keep"); strings.Contains(out, "taken back") {
		t.Errorf("an automatic prompt that was not sent is not above: %q", out)
	}
}

func switchCLIProject(t *testing.T) (string, string) {
	t.Helper()
	dir, transcript := handoffProject(t, "")
	t.Setenv("WIPNOTE_PROJECT_DIR", dir)
	t.Setenv("WIPNOTE_DELEGATE_RUN", "")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv("CLAUDE_CODE_SESSION_ID", handoffSID)
	t.Chdir(dir)
	line := fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"id":"ready","usage":{"input_tokens":250000,"output_tokens":1}}}`+"\n", time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano))
	if err := os.WriteFile(transcript, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	return dir, transcript
}
func TestSwitchWaitsForClear(t *testing.T) {
	dir, _ := switchCLIProject(t)
	run := func(args ...string) string {
		cmd := usageCmd()
		cmd.SetArgs(args)
		cmd.SetIn(strings.NewReader("late start"))
		var out bytes.Buffer
		cmd.SetOut(&out)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	var d struct{ ID string }
	if got := run("switch"); json.Unmarshal([]byte(got), &d) != nil || d.ID == "" {
		t.Fatal(got)
	}
	args := []string{"switch", "--source", handoffSID, "--delivery", d.ID}
	if got := run(append(args, "--may-switch")...); !strings.Contains(got, `"action":"switch"`) {
		t.Fatal(got)
	}
	hooks.RecordSessionEndNote(&hooks.CloudEvent{SessionID: handoffSID, Reason: "clear"}, dir)
	const fresh = "ab1c2d3e-aaaa-bbbb-cccc-111122223333"
	t.Setenv("CLAUDE_CODE_SESSION_ID", fresh)
	done := make(chan error, 1)
	go func() {
		time.Sleep(100 * time.Millisecond)
		_, err := hooks.SessionStart(&hooks.CloudEvent{SessionID: fresh, Source: "clear", Harness: hooks.HarnessClaude, CWD: dir}, dir)
		done <- err
	}()
	got := run(append(args, "--pending")...)
	if err := <-done; err != nil || !strings.Contains(got, `"prompt":"late start"`) {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestSwitchAttachmentBridge(t *testing.T) {
	dir, transcript := switchCLIProject(t)
	cmd := usageCmd()
	cmd.SetArgs([]string{"switch", "--attachment"})
	cmd.SetIn(strings.NewReader("explain"))
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	e := &hooks.CloudEvent{SessionID: handoffSID, CWD: dir, Prompt: "explain", Harness: hooks.HarnessClaude, TranscriptPath: transcript}
	if r, err := hooks.UserPrompt(e); err != nil || r.Decision == "block" {
		t.Fatal(r, err)
	}
	if r, err := hooks.UserPrompt(e); err != nil || r.Decision != "block" {
		t.Fatal(r, err)
	}
}
