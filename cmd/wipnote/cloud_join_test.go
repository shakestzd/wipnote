package main

import (
	"path/filepath"
	"strings"
	"testing"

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
