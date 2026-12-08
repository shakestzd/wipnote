package main

import "os/exec"

// Limit on Windows: only the claude process is killed. A process it started can
// keep running, at the deadline and after claude exits. Stopping those needs a
// Job Object, which wipnote does not create.
func ownGroup(*exec.Cmd) {}

func killGroup(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

// endedByKill is false here: Windows does not mark a killed process, so a
// claude that lingers after its result counts as a failed probe.
func endedByKill(error) bool { return false }
