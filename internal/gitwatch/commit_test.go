package gitwatch

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

const commitAPI = "gh api repos/{owner}/{repo}/commits/c0"

// commitRunner answers the reads of commit c0 on branch b, which has no PR.
func commitRunner(t *testing.T, answers map[string]string) *FakeRunner {
	t.Helper()
	r := &FakeRunner{Results: map[string]FakeResult{}}
	probe := &FakeRunner{Results: map[string]FakeResult{}}
	_, _ = BuildSnapshot(context.Background(), probe, "b", fixedNow)
	for _, call := range probe.Calls {
		r.Results[call] = FakeResult{Stdout: "[]"}
	}
	for path, text := range map[string]string{
		commitAPI + "/check-runs?per_page=100&page=1":              `{"total_count":0,"check_runs":[]}`,
		commitAPI + "/status?per_page=100&page=1":                  `{"total_count":0,"statuses":[]}`,
		"gh api repos/{owner}/{repo}/actions/workflows?per_page=1": `{"total_count":0}`,
	} {
		r.Results[path] = FakeResult{Stdout: text}
	}
	for path, text := range answers {
		r.Results[path] = FakeResult{Stdout: text}
	}
	return r
}

func TestBranchSnapshot_ReadsEveryPageOfChecks(t *testing.T) {
	var first []string
	for i := range 100 {
		first = append(first, fmt.Sprintf(`{"id":%d,"name":"unit-%d","status":"completed","conclusion":"success"}`, i, i))
	}
	// A check that began between the two reads moved unit-99 to the second page too.
	second := `{"id":99,"name":"unit-99","status":"completed","conclusion":"success"},{"id":100,"name":"last","status":"completed","conclusion":"failure"}`
	r := commitRunner(t, map[string]string{
		commitAPI + "/check-runs?per_page=100&page=1": `{"total_count":101,"check_runs":[` + strings.Join(first, ",") + `]}`,
		commitAPI + "/check-runs?per_page=100&page=2": `{"total_count":101,"check_runs":[` + second + `]}`,
	})
	s, err := BranchSnapshot(context.Background(), r, "b", "c0")
	if err != nil || !s.Available || s.Counts.Fail != 1 || s.Counts.Total != 101 {
		t.Fatalf("snapshot = %+v, %v", s, err)
	}
}

func TestBranchSnapshot_ReadsCommitStatuses(t *testing.T) {
	r := commitRunner(t, map[string]string{
		commitAPI + "/status?per_page=100&page=1": `{"total_count":1,"statuses":[{"context":"ci/old","state":"failure","target_url":"https://ci.example/1"}]}`,
	})
	s, err := BranchSnapshot(context.Background(), r, "b", "c0")
	if err != nil || s.Counts.Fail != 1 || s.Checks[0].Name != "ci/old" || s.Checks[0].Link != "https://ci.example/1" || s.Reason != "" {
		t.Fatalf("snapshot = %+v, %v", s, err)
	}
	r.Results[commitAPI+"/status?per_page=100&page=1"] = FakeResult{Stderr: "HTTP 403", Exit: 1}
	if s, err = BranchSnapshot(context.Background(), r, "b", "c0"); err != nil || !s.Available || !strings.Contains(strings.Join(s.Notes, " "), "statuses") {
		t.Errorf("unreadable statuses leave no note: %+v, %v", s, err)
	}
}

func TestBranchSnapshot_TellsNoCIFromNoneYet(t *testing.T) {
	const workflows = "gh api repos/{owner}/{repo}/actions/workflows?per_page=1"
	for answer, want := range map[string]string{`{"total_count":2}`: "yet", `{"total_count":0}`: "no workflow"} {
		s, err := BranchSnapshot(context.Background(), commitRunner(t, map[string]string{workflows: answer}), "b", "c0")
		if err != nil || !s.Available || !strings.Contains(s.Reason, want) {
			t.Errorf("%s: reason %q, %v, want %q", answer, s.Reason, err, want)
		}
	}
}
