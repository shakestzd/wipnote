package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

func TestCloudWatchHelp(t *testing.T) {
	help := delegateWatchCmd().Long
	if !strings.Contains(help, "records final delivery receipts") || !strings.Contains(help, "6 for unknown") || !strings.HasSuffix(help, waitExitHelp) {
		t.Fatal(help)
	}
}

func TestCloudCommandsLeaveNoHolder(t *testing.T) {
	for _, kind := range []string{"spawn", "review", "probe"} {
		t.Run(kind, func(t *testing.T) {
			p, root, id := cloudFixture(t)
			proveFixture(t, root)
			dir := filepath.Join(root, ".wipnote")
			switch kind {
			case "spawn":
				mustCLI(t, "delegate", "spawn", "remote", "--cloud", "--work-item", id)
				mustCLI(t, "delegate", "wait", "remote", "--timeout", "10s")
			case "review":
				mustCLI(t, "delegate", "run", "--work-item", id, "--", "codex", "exec", "--cloud", "Review")
			case "probe":
				proof := readText(t, filepath.Join(dir, "cloud-proof-codex.json"))
				t.Setenv("ANSWER", strings.ReplaceAll(proof, `"`, `\"`))
				p.script(t, "codex", `if [ "$1" = --version ]; then echo codex-cli 0.180.0; exit; fi
echo '{"type":"thread.started","thread_id":"probe"}'
printf '%s\n' '{"type":"item.completed","item":{"type":"agent_message","text":"'"$ANSWER"'"}}' '{"type":"turn.completed"}'
`)
				mustCLI(t, "cloud", "probe", "--harness", "codex")
			}
			rows, err := claimledger.NewStore(dir).ReadAll()
			if err != nil || len(rows) != 0 {
				t.Errorf("claims: %+v, %v", rows, err)
			}
			if kind != "spawn" {
				if got := mustCLI(t, "delegate", "watch", "--timeout", "1s"); strings.TrimSpace(got) != session.WatchNone {
					t.Errorf("closed %s: %q", kind, got)
				}
			}
		})
	}
}

// killedReview is the name of a review whose command was killed, and whose row
// is still open.
func killedReview(t *testing.T) string {
	t.Helper()
	p, id := flakyCodex(t)
	p.write(t, "../../busy", "")
	child := exec.Command(os.Args[0], "-test.run", "^TestCloudReviewProcess$")
	child.Env = append(os.Environ(), "CLOUD_REVIEW_ITEM="+id, "CLOUD_REVIEW_HOME="+os.Getenv("HOME"))
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	out := ""
	for range 200 {
		if out = mustCLI(t, "delegate", "list", "--json"); strings.Contains(out, `"running"`) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	name := regexp.MustCompile(`"(cloud-[^"]+)"`).FindStringSubmatch(out)
	if name == nil || !strings.Contains(out, `"running"`) {
		t.Fatalf("no review runs: %s", out)
	}
	return name[1]
}

// The look that finds a killed review also closes its row, so only that watch
// can report the end.
func TestCloudWatchReportsKilledReview(t *testing.T) {
	t.Run("all", func(t *testing.T) {
		name := killedReview(t)
		got := mustCLI(t, "delegate", "watch", "--timeout", "10s")
		if !strings.HasSuffix(got, " name="+name+" state=gone\n"+session.WatchNone+"\n") {
			t.Errorf("watch printed %q", got)
		}
	})
	t.Run("named", func(t *testing.T) {
		name := killedReview(t)
		code := captureWaitExit(t)
		got := mustCLI(t, "delegate", "watch", name, "--timeout", "10s")
		if !strings.HasSuffix(got, " name="+name+" state=gone\n") || strings.Count(got, "\n") != 1 {
			t.Errorf("watch printed %q", got)
		}
		if *code != session.GoneExit {
			t.Errorf("exit %d, want %d", *code, session.GoneExit)
		}
	})
}
