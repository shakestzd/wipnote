package main

import (
	"context"
	"os/exec"
	"time"
)

// agyHelpFn returns the text of `agy --help`, which agy prints on stderr. It
// is a package-level var so tests can describe an agy version without one.
var agyHelpFn = func() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "agy", "--help")
	cmd.WaitDelay = time.Second // a child that holds the pipe must not hold boot
	out, err := cmd.CombinedOutput()
	return string(out), err
}
