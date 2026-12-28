package codex

import "strings"

// ChangeDirs returns every folder that -C or --cd names in args, in each
// spelling Codex accepts. It stops at "--": words after it are prompt text.
func ChangeDirs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			return out
		case a == "-C" || a == "--cd":
			if i+1 < len(args) {
				i++
				out = append(out, args[i])
			}
		case strings.HasPrefix(a, "--cd="):
			out = append(out, strings.TrimPrefix(a, "--cd="))
		case strings.HasPrefix(a, "-C"):
			out = append(out, strings.TrimPrefix(strings.TrimPrefix(a, "-C"), "="))
		}
	}
	return out
}
