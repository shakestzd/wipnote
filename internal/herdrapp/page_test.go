package herdrapp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestConfigPageScripts runs the page's own tests. They need a node that can
// stand in for the modules of the Herdr app (22.15 or later), and a build of
// wipnote for the tests that drive the page against the real commands.
func TestConfigPageScripts(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	if err := exec.Command(node, "-e", `process.exit(require("node:module").registerHooks ? 0 : 1)`).Run(); err != nil {
		t.Skip("this node is older than 22.15")
	}
	cli := filepath.Join(t.TempDir(), "wipnote")
	if out, err := exec.Command("go", "build", "-o", cli, "github.com/shakestzd/wipnote/cmd/wipnote").CombinedOutput(); err != nil {
		t.Fatalf("build wipnote: %v\n%s", err, out)
	}
	tests, err := filepath.Glob("assets/wipnote-config/tests/*.test.mjs")
	if err != nil || len(tests) == 0 {
		t.Fatalf("no tests found: %v", err)
	}
	run := exec.Command(node, append([]string{"--test"}, tests...)...)
	run.Env = append(os.Environ(), "WIPNOTE_CLI="+cli)
	out, err := run.CombinedOutput()
	if err != nil || strings.Contains(string(out), "# SKIP") {
		t.Fatalf("%v\n%s", err, out)
	}
}
