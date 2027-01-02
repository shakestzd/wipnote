package cloud

import (
	"slices"
	"strings"
)

// ReviewPrompt returns the prompt of the one delegate run call that becomes
// wipnote's own cloud review: codex exec with --cloud, --json or not, and one
// prompt. It only routes. Every other call stays a plain run, which the gate
// (package cloudgate) judges before its process starts.
func ReviewPrompt(argv []string) (prompt string, ok bool) {
	if len(argv) < 2 || argv[0] != "codex" || (argv[1] != "exec" && argv[1] != "e") || !slices.Contains(argv, "--cloud") {
		return "", false
	}
	// The review's own start adds both flags, and takes the environment from the
	// stored definition.
	rest := slices.DeleteFunc(slices.Clone(argv[2:]), func(w string) bool { return w == "--cloud" || w == "--json" })
	if len(rest) != 1 || strings.HasPrefix(rest[0], "-") {
		return "", false
	}
	return rest[0], true
}
