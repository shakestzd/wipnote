package main

import (
	"strings"
	"testing"
)

// delegate profiles prints each profile, review included, from the session map.
func TestDelegateProfiles_ListsReview(t *testing.T) {
	out, err := runCLI(t, "delegate", "profiles")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"simple", "standard", "deep", "full", "review", "haiku", "sonnet", "opus", "NotebookEdit", "read-only"} {
		if !strings.Contains(out, want) {
			t.Errorf("delegate profiles lacks %q:\n%s", want, out)
		}
	}
	var reviewLine string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "review") {
			reviewLine = l
		}
	}
	cols := strings.Fields(reviewLine) // name, model, effort, tools
	if len(cols) < 4 || cols[1] != "sonnet" || cols[2] != "medium" || strings.Contains(cols[3], "Edit") || strings.Contains(cols[3], "Write") {
		t.Errorf("review line = %q", reviewLine)
	}
}

func TestDelegateList_IncompleteBranchHelp(t *testing.T) {
	help := strings.Join(strings.Fields(delegateListCmd().Long), " ")
	if !strings.Contains(help, "more than 20 pull requests") || !strings.Contains(help, "saved pull request state") {
		t.Error("list help must explain the saved pull request state for branches with more than 20 pull requests")
	}
}
