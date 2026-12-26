package worktree

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// programUsing names a program with an open file or working directory whose path
// holds mark, or returns "".
func programUsing(mark string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// -w, -n, -P and -l skip warnings and the lookup of host, port and user names.
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-w", "-n", "-P", "-l", "-F", "pcn").Output()
	// lsof also exits 1 when it could not read one of the processes.
	if ctx.Err() != nil || (err != nil && len(out) == 0) {
		return "", fmt.Errorf("lsof: %w", err)
	}
	return findInLsof(string(out), mark), nil
}

// findInLsof reads lsof's -F output: a p line and a c line start each process,
// and an n line names each file it has open.
func findInLsof(out, mark string) string {
	var pid, name string
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			continue
		}
		switch value := line[1:]; line[0] {
		case 'p':
			pid, name = value, ""
		case 'c':
			name = value
		case 'n':
			if strings.Contains(value, mark) {
				return describeProgram(name, pid)
			}
		}
	}
	return ""
}
