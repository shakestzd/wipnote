package gitwatch

// The kinds of a Finding.
const (
	FindingCheck    = "failed-check"
	FindingThread   = "review-thread"
	FindingConflict = "conflict"
)

// Finding is one thing a pull request needs before it can merge. ID stays the
// same while the same thing is open. Version changes when there is something
// new to act on: the head commit of a failed check, the last comment of a thread.
type Finding struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Version string `json:"version"`
	Title   string `json:"title"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line,omitempty"`
	Author  string `json:"author,omitempty"`
	Trusted bool   `json:"trusted"` // may start a fix without asking the person
	Text    string `json:"text,omitempty"`
	Link    string `json:"link,omitempty"`
}
