package cloud

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// The page repeats the limits for its readers. A changed limit fails here until the
// page says the same.
func TestLimits_AreWhatTheDocsSay(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "design", "delegate.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Codex " + MinCodexVersion + " or later",
		fmt.Sprintf("Cloud runs have %d slots", MaxWorkers),
		fmt.Sprintf("again after %.0f seconds, and then ever more rarely, down to every %.0f seconds", firstRemotePoll.Seconds(), maxRemotePoll.Seconds()),
		fmt.Sprintf("After %.0f minutes the next `list`, `wait` or `result` asks GitHub", PendingAge.Minutes()),
		fmt.Sprintf("`wait` exits %d.", session.UnknownExit),
		fmt.Sprintf("One Git call may take %.0f seconds. A fetch and the checkout of a clone may take %.0f minutes.", gitTimeout.Seconds(), slowGitTimeout.Minutes()),
		fmt.Sprintf("leaves %.0f seconds to collect", cleanupTime.Seconds()),
		fmt.Sprintf("| %d | wait: `gone`", session.GoneExit),
		fmt.Sprintf("| %d | wait: `blocked`", session.BlockedExit),
		fmt.Sprintf("| %d | wait, watch: `not_started`", session.NotStartedExit),
		fmt.Sprintf("| %d | wait, watch: `unknown`", session.UnknownExit),
		fmt.Sprintf("| %d | wait: the timeout passed", session.TimeoutExit),
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("docs/design/delegate.md does not say %q", want)
		}
	}
}
