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
	"github.com/shakestzd/wipnote/core/usage"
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

// A refusal names `wipnote usage keep`. The command must free the session that
// showed it: the cleared one and the fresh one.
func TestSwitchKeepReleasesHere(t *testing.T) {
	for _, sid := range []string{handoffSID, modFresh} {
		r := &replyRecorder{t: t}
		r.hold("")
		r.ask(handoffSID, "--may-switch")
		r.clear()
		r.start()
		submit := func() *hooks.HookResult {
			res, err := hooks.UserPrompt(&hooks.CloudEvent{SessionID: sid, CWD: r.dir, Harness: hooks.HarnessClaude, Prompt: "hello",
				TranscriptPath: findTranscript(usage.DefaultProjectsRoot(), sid)})
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
		if res := submit(); res.Decision != "block" || !strings.Contains(res.Reason, "wipnote usage keep") {
			t.Fatalf("%s: %+v", sid, res)
		}
		r.run(sid, "", "keep")
		if res := submit(); res.Decision == "block" || !strings.Contains(res.SystemMessage, "move me") {
			t.Fatalf("%s: %+v", sid, res)
		}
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
