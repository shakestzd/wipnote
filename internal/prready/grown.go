package prready

import (
	"crypto/sha256"
	"fmt"
	"slices"
)

// hit is one occurrence of what a rule refuses.
type hit struct {
	// id is a hash of the content that breaks the rule, and says nothing about
	// where it is: a rebase gives every commit a new name, and a file can get one.
	id string
	// files is how many times the final files hold it more than the base. The
	// hits themselves count the history: a line that a later commit took out can
	// come back to the files, and the history then holds no more of it.
	files  int
	reason string // of a text rule, whose finding can hold several
	line   int
	// For a notice: the file, "" for another text, and the place in words.
	file, where string
	certain     bool
}

func contentID(content string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(content))) }

// about are the hits of a finding with one reason for all of them.
func about(contents ...string) []hit {
	out := make([]hit, len(contents))
	for i, content := range contents {
		out[i].id = contentID(content)
	}
	return out
}

// summary is the reason of a finding of a text rule: its first hit, and on how
// many lines there are more.
func summary(hits []hit) string {
	lines := map[int]bool{}
	for _, h := range hits {
		lines[h.line] = true
	}
	if len(lines) == 1 {
		return hits[0].reason
	}
	return fmt.Sprintf("%s, and so do %d more lines", hits[0].reason, len(lines)-1)
}

// tally is how often a state of the branch holds one content.
type tally struct{ history, files int }

func tallies(all []Finding) map[[2]string]tally {
	out := map[[2]string]tally{}
	for _, f := range all {
		for _, h := range f.hits {
			k := [2]string{f.Rule, h.id}
			out[k] = tally{out[k].history + 1, h.files}
		}
	}
	return out
}

// Grown returns the findings of now with content that before held fewer times,
// in the history or in the final files. Its reason names only that. Where the
// history holds more, what goes beyond the old number is new.
func Grown(before, now []Finding) []Finding {
	old, all, seen := tallies(before), tallies(now), map[[2]string]int{}
	var out []Finding
	for _, f := range now {
		f.hits = slices.DeleteFunc(slices.Clone(f.hits), func(h hit) bool {
			k := [2]string{f.Rule, h.id}
			seen[k]++
			if all[k].history > old[k].history {
				return seen[k] <= old[k].history
			}
			return all[k].files <= old[k].files
		})
		if len(f.hits) == 0 {
			continue
		}
		if f.hits[0].reason != "" {
			f.Reason, f.shown = summary(f.hits), f.hits
		}
		out = append(out, f)
	}
	return out
}
