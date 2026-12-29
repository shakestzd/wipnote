package propen

import (
	"encoding/json"
	"slices"
	"strings"
)

// Record is what a work item keeps of a review. It holds no finding text.
// String writes it and FindPass reads it, and nothing else knows the form.
type Record struct {
	Number int    `json:"pr"`
	URL    string `json:"url"`
	Verdict
	Reviewer string `json:"reviewer"`
	Base     string `json:"base"`
	Commit   string `json:"commit"`
	Tree     string `json:"tree"` // fingerprint of the reviewed files of Commit
	Run      string `json:"run"`  // the delegation run that has the report
}

// recordAny starts a record of every version, and recordPrefix one of the
// version that this code writes. A changed field means a new version.
const (
	recordAny    = "Principal review v"
	recordPrefix = recordAny + "1 "
)

// String is the note text.
func (r Record) String() string {
	data, _ := json.Marshal(r) // strings and numbers always encode
	return recordPrefix + string(data)
}

// complete reports that a record that was read had every field a review needs.
func (r Record) complete() bool {
	return r.Number > 0 && r.Blocking >= 0 && !slices.Contains([]string{r.URL, r.Reviewer, r.Commit, r.Tree, r.Base, r.Run}, "")
}

// FindPass returns the review that lets these files merge into base: the
// newest record for exactly this tree and base, when its verdict passes. notes
// are oldest first. A record that this version cannot read could be the newest
// one, so nothing older than it counts. That includes one with a field missing.
func FindPass(notes []string, tree, base string) (Record, bool) {
	for _, text := range slices.Backward(notes) {
		if !strings.HasPrefix(text, recordAny) {
			continue
		}
		r := Record{Verdict: Verdict{Blocking: -1}} // stays when the record has no count
		data, ok := strings.CutPrefix(text, recordPrefix)
		if !ok || json.Unmarshal([]byte(data), &r) != nil || !r.complete() {
			return Record{}, false
		}
		if r.Tree == tree && r.Base == base {
			return r, r.Pass()
		}
	}
	return Record{}, false
}
