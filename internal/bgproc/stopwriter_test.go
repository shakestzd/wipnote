package bgproc

import (
	"context"
	"errors"
	"testing"

	"github.com/shakestzd/wipnote/observe/otel/collector"
)

// StopWriter stops the lease-named writer of this project by its pid, with
// the same argv check that doctor --restart-all uses.
func TestStopWriter_StopsThisProjectsWriter(t *testing.T) {
	root := mkProject(t)
	child := startChild(t, "sleep", nil, "--project-dir", root, "_serve-child", "--headless")

	if err := StopWriter(context.Background(), root, child.Process.Pid, testOpts()); err != nil {
		t.Fatalf("StopWriter: %v", err)
	}
	waitGone(t, child.Process.Pid)
}

// A pid whose argv is another project's writer, or not a writer at all, is
// never signalled.
func TestStopWriter_RefusesProcessThatIsNotOurs(t *testing.T) {
	root := mkProject(t)
	cases := map[string][]string{
		"other project": {"--project-dir", mkProject(t), "_serve-child", "--headless"},
		"not a writer":  {"--project-dir", root, "otel-collect", "--shared"},
	}
	for name, argv := range cases {
		child := startChild(t, "sleep", nil, argv...)
		err := StopWriter(context.Background(), root, child.Process.Pid, testOpts())
		if !errors.Is(err, ErrNoLongerOurs) {
			t.Errorf("%s: err = %v, want ErrNoLongerOurs", name, err)
		}
		if !collector.PIDAlive(child.Process.Pid) {
			t.Errorf("%s: StopWriter signalled a process that is not this project's writer", name)
		}
	}
}
