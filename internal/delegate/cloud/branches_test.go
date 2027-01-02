package cloud

import (
	"context"
	"strings"
	"testing"
)

func TestCollect_ReportsARewoundDefaultBranch(t *testing.T) {
	for _, known := range []bool{true, false} {
		r := newTestRepo(t)
		old := r.commit("gone")
		if known {
			r.push("main")
		} else { // the project never saw the commit that GitHub had
			old = strings.Repeat("ab", 20)
		}
		base := runGit(t, r.project, "rev-parse", "HEAD~1")
		runGit(t, r.project, "reset", "-q", "--hard", "HEAD~1")
		next := r.commit("replacement")
		r.push("main")
		s := Session{Commit: base, DefaultBranch: "main", DefaultCommit: old, State: StateStarted}
		got, err := Collect(context.Background(), r.project, testRun, s, false)
		strays := strings.Join(got.Strays, "\n")
		if err != nil || !strings.Contains(strays, "main rewound from "+old+" to "+next) {
			t.Errorf("known %v: strays %q, %v", known, strays, err)
		}
		if known && !strings.Contains(strays, "main "+next) {
			t.Errorf("the new commit is not reported: %q", strays)
		}
	}
}

// A default branch that cannot be read does not hide the worker's commits.
func TestCollect_KeepsCommitsBesideAnError(t *testing.T) {
	r := newTestRepo(t)
	base := runGit(t, r.project, "rev-parse", "HEAD")
	sha := r.branch(WorkBranch(testRun))
	r.push(WorkBranch(testRun))
	s := Session{Commit: base, DefaultBranch: "removed", DefaultCommit: base, State: StateStarted}
	got, err := Collect(context.Background(), r.project, testRun, s, false)
	if err == nil || !strings.Contains(err.Error(), "removed") || len(got.Commits) != 1 || got.Commits[0] != sha {
		t.Fatalf("Collect = %+v, %v", got, err)
	}
}
