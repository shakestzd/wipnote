package cloudgate

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// starters are the files that start a vendor's tool. Each asks the gate.
var starters = []string{
	"cmd/wipnote/delegate_boot.go",
	"internal/delegate/cloud/claude.go",
	"internal/delegate/cloud/codex_turn.go",
	"internal/delegate/cloud/followup.go",
	"internal/delegate/oneshot/exec.go",
}

// helpers start other programs: git, ps, gh, herdr, devcontainer up, and a tool
// only to ask for its version, help, sign-in or server list. session/spawn.go
// types wipnote's own boot line, and delegate_boot.go asks the gate.
var helpers = []string{
	"cmd/wipnote/cloud_env_open.go",
	"cmd/wipnote/delegate_boot_agy.go",
	"cmd/wipnote/delegate_queue.go",
	"internal/delegate/cloud/binary.go",
	"internal/delegate/cloud/codex.go",
	"internal/delegate/cloud/git.go",
	"internal/delegate/codex/doctor.go",
	"internal/delegate/codex/probe.go",
	"internal/delegate/container/devcontainer.go",
	"internal/delegate/container/doctor.go",
	"internal/delegate/container/paths.go",
	"internal/delegate/session/lean_mcp.go",
	"internal/delegate/session/load.go",
	"internal/delegate/session/procs.go",
	"internal/delegate/session/spawn.go",
	"internal/delegate/session/prstate.go",
}

var processStart = regexp.MustCompile(`exec\.Command|syscall\.Exec|os\.StartProcess|RunInOwnPane\(ctx, [cd]`)

// typists type into a live worker. True means that the text is not wipnote's own
// from its first word, so the file asks the gate.
var typists = map[string]bool{
	"internal/delegate/session/answer.go":            true,
	"internal/delegate/session/brief_antigravity.go": false,
	"internal/delegate/session/mail.go":              false,
}

// A new place that starts a process must be put in one of the two lists, and no
// one but the cloud service makes a pass.
func TestEveryProcessStartIsKnown(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	var files []string
	for _, pattern := range []string{"cmd/wipnote/delegate*.go", "cmd/wipnote/cloud*.go", "internal/delegate/*.go", "internal/delegate/*/*.go"} {
		found, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	for _, path := range files {
		name, _ := filepath.Rel(root, path)
		if strings.HasSuffix(name, "_test.go") || strings.Contains(name, "/herdr/") || strings.Contains(name, "/cloudgate/") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		starter := slices.Contains(starters, name)
		if starter && !strings.Contains(text, "cloudgate.Admit(") {
			t.Errorf("%s starts a tool and does not ask the gate", name)
		}
		if processStart.MatchString(text) && !starter && !slices.Contains(helpers, name) {
			t.Errorf("%s starts a process. Ask cloudgate.Admit first, or add it to helpers here", name)
		}
		if strings.Contains(text, "Herdr.Prompt(") {
			asks, known := typists[name]
			if !known || asks && !strings.Contains(text, "cloudgate.CheckMessage(") {
				t.Errorf("%s types into a live worker. Ask cloudgate.CheckMessage first, or add it to typists here", name)
			}
		}
		if strings.Contains(text, "cloudgate.Grant(") && name != "internal/delegate/cloud/service.go" {
			t.Errorf("%s gives itself a pass", name)
		}
	}
}
