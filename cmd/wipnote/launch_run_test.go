package main

import (
	"os/exec"
	"testing"

	"github.com/shakestzd/wipnote/internal/launcher"
)

// TestRunHarnessWithCleanupCore_NonZeroExit verifies the core returns the
// child's non-zero exit code for ordinary error returns.
func TestRunHarnessWithCleanupCore_NonZeroExit(t *testing.T) {
	c := exec.Command("/bin/sh", "-c", "exit 7")
	res := launcher.RunHarnessWithCleanupCore(c, nil)
	if res.Err != nil {
		t.Errorf("Err = %v, want nil", res.Err)
	}
	if res.ReraiseSig != 0 {
		t.Errorf("ReraiseSig = %v, want 0", res.ReraiseSig)
	}
	if res.ExitCode != 7 {
		t.Errorf("ExitCode = %d, want 7", res.ExitCode)
	}
}

// TestRunHarnessWithCleanup_NormalExit asserts that cleanup runs and the
// helper returns nil when the child exits successfully.
func TestRunHarnessWithCleanup_NormalExit(t *testing.T) {
	cleanupCalled := false
	cleanup := func() { cleanupCalled = true }

	c := exec.Command("/bin/sh", "-c", "exit 0")
	if err := runHarnessWithCleanup(c, cleanup); err != nil {
		t.Errorf("expected nil error on success, got: %v", err)
	}
	if !cleanupCalled {
		t.Error("cleanup was not invoked on normal exit")
	}
}
