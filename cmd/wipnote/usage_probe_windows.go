package main

import "os/exec"

// killGroupOnCancel keeps the default on Windows, which has no process groups
// to signal: the end of the context kills the probe process only.
func killGroupOnCancel(*exec.Cmd) {}
