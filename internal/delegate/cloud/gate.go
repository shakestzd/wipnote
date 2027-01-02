package cloud

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// NamesCloud reports whether a tool's arguments hold a flag that sends work to a
// vendor cloud. It looks at every word, also after --: a flag before it can take
// the -- as its value, and no prompt is one of these words alone.
func NamesCloud(tool string, args []string) bool {
	flags := []string{"--cloud"}
	if base := filepath.Base(tool); base == "claude" || base == "ccx" {
		flags = append(flags, "--remote") // claude's older name for --cloud
	}
	return slices.ContainsFunc(args, func(word string) bool {
		name, _, _ := strings.Cut(word, "=")
		return slices.Contains(flags, name)
	})
}

// ReviewPrompt is the gate of delegate run. It returns the prompt of the one tool
// call that wipnote routes to its own cloud review, and refuses every other call
// that names the cloud. cloud is false for a call that stays on this computer.
func ReviewPrompt(argv []string) (prompt string, cloud bool, err error) {
	if len(argv) == 0 || !NamesCloud(argv[0], argv[1:]) {
		return "", false, nil
	}
	refusal := fmt.Errorf("delegate run: this call would send work to the cloud unchecked. Use delegate run -- codex exec --cloud PROMPT for a review, or delegate spawn NAME --cloud for a worker")
	if argv[0] != "codex" || (argv[1] != "exec" && argv[1] != "e") {
		return "", true, refusal
	}
	// The review's own start adds both flags, and takes the environment from the
	// stored definition.
	rest := slices.DeleteFunc(slices.Clone(argv[2:]), func(w string) bool { return w == "--cloud" || w == "--json" })
	if len(rest) != 1 || strings.HasPrefix(rest[0], "-") {
		return "", true, refusal
	}
	return rest[0], true, nil
}
