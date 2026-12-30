package config

import (
	"fmt"
	"strings"
)

// lineDiff shows the changed lines of before and after as one hunk. A nil
// side is a file that does not exist.
func lineDiff(name string, before, after []byte) string {
	a, b := diffLines(before), diffLines(after)
	start := 1
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
		start++
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", name, name)
	switch {
	case len(a)+len(b) > 0:
	case before == nil:
		return out.String() + "New empty file.\n"
	case after == nil:
		return out.String() + "Deleted empty file.\n"
	default:
		return out.String() + "No visible change: the changed value is hidden.\n"
	}
	offset := func(n int) int {
		if n == 0 {
			return start - 1
		}
		return start
	}
	fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", offset(len(a)), len(a), offset(len(b)), len(b))
	for _, s := range a {
		out.WriteString("-" + s + "\n")
	}
	for _, s := range b {
		out.WriteString("+" + s + "\n")
	}
	return out.String()
}

func diffLines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	rows := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if b[len(b)-1] != '\n' {
		rows[len(rows)-1] += "\n\\ No newline at end of file"
	}
	return rows
}
