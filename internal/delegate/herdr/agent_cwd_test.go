package herdr

import (
	"encoding/json"
	"testing"
)

// An agent list entry carries the pane cwd and, when herdr can resolve it,
// the foreground process's cwd (herdr CLI reference, agent list).
func TestWireAgent_CwdAndForegroundCwd(t *testing.T) {
	for _, tc := range []struct{ raw, cwd, fg string }{
		{`{"pane_id":"w1:p2","agent":"claude","agent_status":"blocked","cwd":"/work/a","foreground_cwd":"/work/b"}`, "/work/a", "/work/b"},
		{`{"pane_id":"w1:p2","agent":"claude","agent_status":"blocked","cwd":"/work/a"}`, "/work/a", ""},
		{`{"pane_id":"w1:p2","agent":"claude","agent_status":"blocked"}`, "", ""},
	} {
		var w wireAgent
		if err := json.Unmarshal([]byte(tc.raw), &w); err != nil {
			t.Fatal(err)
		}
		if a := w.agent(); a.Cwd != tc.cwd || a.ForegroundCwd != tc.fg || a.State != StateBlocked {
			t.Fatalf("%s -> %+v, want cwd %q foreground %q", tc.raw, a, tc.cwd, tc.fg)
		}
	}
}
