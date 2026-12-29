package gitwatch

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Buckets a check falls into, as gh names them.
const (
	BucketPass     = "pass"
	BucketFail     = "fail"
	BucketPending  = "pending"
	BucketSkipping = "skipping"
	BucketCancel   = "cancel"
)

// checkFields is the --json field list asked of gh pr checks. gh has no
// required-ness field here; MarkRequired sets Check.Required from the
// review GraphQL call.
const checkFields = "name,state,bucket,startedAt,completedAt,link,workflow,event"

// checkKey is the identity of a check: its name and, for an Actions run, its
// workflow name (empty for a status context or a non-Actions app). Compare
// checks by it, never by joined text, since either name can hold a slash.
type checkKey struct{ Name, Workflow string }

func (c Check) key() checkKey { return checkKey{Name: c.Name, Workflow: c.Workflow} }

// Check is one CI check on a pull request.
type Check struct {
	Name        string     `json:"name"`
	Workflow    string     `json:"workflow"`
	Bucket      string     `json:"bucket"`
	Required    bool       `json:"required"`
	StartedAt   *time.Time `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Link        string     `json:"link"`
}

// rawCheck is one row of gh pr checks --json output.
type rawCheck struct {
	Name        string    `json:"name"`
	State       string    `json:"state"`
	Bucket      string    `json:"bucket"`
	StartedAt   time.Time `json:"startedAt"`
	CompletedAt time.Time `json:"completedAt"`
	Link        string    `json:"link"`
	Workflow    string    `json:"workflow"`
	Event       string    `json:"event"`
}

// noChecksReported is how gh pr checks says a PR has no CI yet (exit 1,
// empty stdout); that is zero checks, not a failed read.
const noChecksReported = "no checks reported"

// FetchChecks reads the checks of PR number n, latest run per check.
func FetchChecks(ctx context.Context, r Runner, n int) ([]Check, error) {
	var raw []rawCheck
	err := ghJSON(ctx, r, &raw, "pr", "checks", strconv.Itoa(n), "--json", checkFields)
	if err != nil && strings.Contains(err.Error(), noChecksReported) {
		return []Check{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("checks for PR #%d: %w", n, err)
	}
	return latestChecks(raw), nil
}

// latestChecks turns rows into checks, the latest run of each.
func latestChecks(raw []rawCheck) []Check {
	unique := eliminateDuplicates(raw)
	checks := make([]Check, 0, len(unique))
	for _, c := range unique {
		checks = append(checks, Check{
			Name:        c.Name,
			Workflow:    c.Workflow,
			Bucket:      resolveBucket(c.State, c.Bucket),
			StartedAt:   realTime(c.StartedAt),
			CompletedAt: realTime(c.CompletedAt),
			Link:        c.Link,
		})
	}
	return checks
}

// realTime is nil for a zero or placeholder time. GitHub reports an
// unfinished completedAt as year 1, so anything before 2000 is "not yet".
func realTime(t time.Time) *time.Time {
	if t.Year() < 2000 {
		return nil
	}
	return &t
}

// resolveBucket trusts gh's bucket when it sent one, except that
// STARTUP_FAILURE is always a failure (gh files it under pending).
func resolveBucket(state, ghBucket string) string {
	if state == "STARTUP_FAILURE" || ghBucket == "" {
		return bucketFor(state)
	}
	return ghBucket
}

// bucketRank orders buckets for display: what needs attention first.
var bucketRank = map[string]int{
	BucketFail: 0, BucketCancel: 1, BucketPending: 2, BucketPass: 3, BucketSkipping: 4,
}

func rankOf(bucket string) int {
	if r, ok := bucketRank[bucket]; ok {
		return r
	}
	return len(bucketRank)
}

// SortChecks orders checks fail, cancel, pending, pass, skipping, then name.
func SortChecks(checks []Check) {
	sort.SliceStable(checks, func(i, j int) bool {
		ri, rj := rankOf(checks[i].Bucket), rankOf(checks[j].Bucket)
		if ri != rj {
			return ri < rj
		}
		return checks[i].Name < checks[j].Name
	})
}
