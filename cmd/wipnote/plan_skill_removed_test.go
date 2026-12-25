package main

import (
	"strings"
)

// firstLines returns at most n lines of s. The removed-skill checks use it.
func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
