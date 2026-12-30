package prready

import (
	"regexp"
	"strconv"
	"strings"
)

// AddedLine is a line the branch adds, at its place in the new file.
type AddedLine struct {
	Path string
	Line int
	Text string
}

// hunk is where a change sits in the old file: Count lines from Start, or
// none, which means lines put in after line Start.
type hunk struct{ Start, Count int }

// filePatch is one file of a git patch.
type filePatch struct {
	Path  string
	New   bool // the old side does not have the file
	Gone  bool // the new side does not have it
	Repo  bool // a submodule, which has no lines of its own
	Hunks []hunk
	Added []AddedLine
	// Removed are the texts of the lines taken out.
	Removed []string
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// parsePatch reads the output of git diff-tree -p --no-renames. It counts the
// lines of each hunk, so a changed line that looks like a header is content.
func parsePatch(patch string) []filePatch {
	var files []filePatch
	oldLeft, newLeft, newLine := 0, 0, 0
	for _, line := range strings.Split(patch, "\n") {
		if oldLeft > 0 || newLeft > 0 {
			f := &files[len(files)-1]
			switch {
			case strings.HasPrefix(line, "+"):
				f.Added = append(f.Added, AddedLine{Path: f.Path, Line: newLine, Text: line[1:]})
				newLeft, newLine = newLeft-1, newLine+1
			case strings.HasPrefix(line, "-"):
				f.Removed = append(f.Removed, line[1:])
				oldLeft--
			case strings.HasPrefix(line, `\`): // no newline at the end of the file
			default:
				oldLeft, newLeft, newLine = oldLeft-1, newLeft-1, newLine+1
			}
			continue
		}
		if names, ok := strings.CutPrefix(line, "diff --git "); ok {
			files = append(files, filePatch{Path: patchPath(names)})
		} else if len(files) > 0 && strings.HasPrefix(line, "new file mode ") {
			files[len(files)-1].New = true
		} else if len(files) > 0 && strings.HasPrefix(line, "deleted file mode ") {
			files[len(files)-1].Gone = true
		} else if len(files) > 0 && strings.HasPrefix(line, "index ") {
			files[len(files)-1].Repo = strings.HasSuffix(line, " 160000")
		} else if m := hunkHeader.FindStringSubmatch(line); m != nil && len(files) > 0 {
			f := &files[len(files)-1]
			oldLeft, newLeft, newLine = count(m[2]), count(m[4]), atoi(m[3])
			f.Hunks = append(f.Hunks, hunk{Start: atoi(m[1]), Count: oldLeft})
		}
	}
	return files
}

// patchPath reads the path from "a/<path> b/<path>". Without renames both
// halves are the same length, so a path with spaces needs no guess.
func patchPath(names string) string {
	half := names[:len(names)/2]
	if q, err := strconv.Unquote(half); err == nil {
		half = q
	}
	return strings.TrimPrefix(half, "a/")
}

// count is a hunk's line count, which git leaves out when it is 1.
func count(s string) int {
	if s == "" {
		return 1
	}
	return atoi(s)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s) // the pattern matched digits
	return n
}
