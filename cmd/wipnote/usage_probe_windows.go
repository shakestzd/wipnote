package main

import "os/exec"

// killGroupOnCancel keeps the default on Windows. Limit: only the claude
// process dies at the deadline. A process it started can keep running, both
// then and after claude exits. Stopping those needs a Job Object, which wipnote
// does not create.
func killGroupOnCancel(*exec.Cmd) (kill func()) { return func() {} }
