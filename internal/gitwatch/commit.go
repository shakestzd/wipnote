package gitwatch

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// A page of a commit's checks holds commitPage entries. A commit with more than
// commitPages pages gets a note.
const (
	commitPage  = 100
	commitPages = 10
)

// BranchSnapshot falls back to the exact pushed commit when there is no PR. It
// reads the commit's check runs and its older commit statuses. Reason says why
// there are none.
func BranchSnapshot(ctx context.Context, r Runner, branch, sha string) (*Snapshot, error) {
	s, err := BuildSnapshot(ctx, r, branch, time.Now)
	if err != nil || s.PR != nil || sha == "" {
		return s, err
	}
	checks, err := commitChecks(ctx, r, s, sha)
	if err != nil {
		s.Available, s.Reason = false, err.Error()
		return s, ctx.Err()
	}
	s.Available, s.Reason = true, ""
	statuses, err := commitStatuses(ctx, r, s, sha)
	if err != nil {
		s.Notes = append(s.Notes, "commit statuses could not be read: "+err.Error())
	}
	s.Checks = append(checks, statuses...)
	if len(s.Checks) == 0 && err == nil {
		s.Reason = whyNoChecks(ctx, r)
	}
	SortChecks(s.Checks)
	s.Counts = countChecks(s.Checks)
	return s, ctx.Err()
}

// commitChecks reads every check run of a commit. Runs that begin meanwhile move
// others to a later page, so an id counts once.
func commitChecks(ctx context.Context, r Runner, s *Snapshot, sha string) ([]Check, error) {
	checks, seen := []Check{}, map[int64]bool{}
	err := eachPage(s, "check runs", func(page int) (int, error) {
		var data struct {
			Runs []struct {
				ID                       int64
				Name, Status, Conclusion string
				Link                     string `json:"html_url"`
			} `json:"check_runs"`
		}
		if err := ghJSON(ctx, r, &data, "api", commitPath(sha, "check-runs", page)); err != nil {
			return 0, err
		}
		for _, run := range data.Runs {
			if run.ID != 0 && seen[run.ID] {
				continue
			}
			seen[run.ID] = true
			state := run.Conclusion
			if state == "" {
				state = run.Status
			}
			checks = append(checks, Check{Name: run.Name, Link: run.Link, Bucket: bucketFor(strings.ToUpper(state))})
		}
		return len(data.Runs), nil
	})
	return checks, err
}

// commitStatuses reads the newest status of each context, which CI services
// outside GitHub Actions still use.
func commitStatuses(ctx context.Context, r Runner, s *Snapshot, sha string) ([]Check, error) {
	var checks []Check
	seen := map[string]bool{}
	err := eachPage(s, "commit statuses", func(page int) (int, error) {
		var data struct {
			Statuses []struct {
				Context, State string
				Link           string `json:"target_url"`
			}
		}
		if err := ghJSON(ctx, r, &data, "api", commitPath(sha, "status", page)); err != nil {
			return 0, err
		}
		for _, st := range data.Statuses {
			if !seen[st.Context] {
				seen[st.Context] = true
				checks = append(checks, Check{Name: st.Context, Link: st.Link, Bucket: bucketFor(strings.ToUpper(st.State))})
			}
		}
		return len(data.Statuses), nil
	})
	return checks, err
}

func commitPath(sha, what string, page int) string {
	return fmt.Sprintf("repos/{owner}/{repo}/commits/%s/%s?per_page=%d&page=%d", sha, what, commitPage, page)
}

// eachPage calls read until a page is not full.
func eachPage(s *Snapshot, what string, read func(page int) (int, error)) error {
	for page := 1; page <= commitPages; page++ {
		if n, err := read(page); err != nil || n < commitPage {
			return err
		}
	}
	s.Notes = append(s.Notes, fmt.Sprintf("the commit has more %s than the first %d, which were read", what, commitPages*commitPage))
	return nil
}

// whyNoChecks tells CI that has not begun from a repository without any. GitHub
// does not say whether another service will still report.
func whyNoChecks(ctx context.Context, r Runner) string {
	var data struct {
		Total *int `json:"total_count"`
	}
	err := ghJSON(ctx, r, &data, "api", "repos/{owner}/{repo}/actions/workflows?per_page=1")
	switch {
	case err != nil || data.Total == nil:
		return "no check has reported on this commit yet, and the repository's workflows could not be read"
	case *data.Total == 0:
		return "no check has reported on this commit, and the repository has no workflow"
	}
	return "no check has reported on this commit yet. The repository has workflows, but they may not run for this branch"
}
