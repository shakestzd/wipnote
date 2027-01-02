package cloud

import "fmt"

// This file holds every sentence that wipnote adds to the text of a cloud run, so
// that no two of them ask for opposite things.

// runKind is what a cloud run is for. It decides what its session is told.
type runKind int

const (
	kindWorker runKind = iota // works on its own branch
	kindReview                // answers and changes nothing. Only Codex runs one
	kindProbe                 // runs the environment's checks and answers with a proof
)

// prompt is the whole text for the vendor: the task, the rules for its kind, and
// with report how to send back the reply of the first turn.
func (r StartRequest) prompt(commit string, report bool) string {
	prompt, answer := r.Brief, "your public summary"
	switch r.Kind {
	case kindWorker:
		prompt += fmt.Sprintf("\nFollow the repository rules. Write failing tests first. Report changes, checks and remaining risks. Do not access the local work store."+
			"\nStart from %s at %s. Test your changes. Push work only to %s. Add a Cloud-Run: %s trailer to every commit. Never merge or open a pull request.",
			r.Branch, commit, WorkBranch(r.RunID), r.RunID)
	case kindReview:
		prompt += "\nFollow the repository rules. Review only. Do not change files or push commits. Do not access the local work store."
	case kindProbe:
		prompt += fmt.Sprintf("\nStart from %s at %s. Never merge or open a pull request.", r.Branch, commit)
		answer = "only that JSON"
	}
	if report {
		prompt += pushReport(answer, r.RunID, 1)
	}
	return prompt
}

// probeTask is the task of a probe of the definition with this hash.
func probeTask(hash, checks string) string {
	return fmt.Sprintf("Cloud probe. Run all checks below. Do not change the project. Return only JSON with hash %q, boolean passed and optional failure naming the failed check and output line. Pass only when every check and setup step succeeds.\n%s", hash, checks)
}

// reportInstruction asks for the reply of a follow-up turn.
func reportInstruction(id string, turn int) string {
	return pushReport("your public summary", id, turn)
}

func pushReport(answer, id string, turn int) string {
	return "\nFinally commit " + answer + " as result.md on a separate branch " + reportBranch(id, turn) + " and push that branch. Include no private data."
}
