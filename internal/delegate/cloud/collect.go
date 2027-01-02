package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func WorkBranch(id string) string { return "delegate/" + id }
func (r StartRequest) prompt(commit string, report bool) string {
	if !r.Managed {
		return r.Brief
	}
	branch := WorkBranch(r.RunID)
	prompt := fmt.Sprintf("%s\nStart from %s at %s. Test your changes. Push work only to %s. Add a Cloud-Run: %s trailer to every commit. Never merge or open a pull request.", r.Brief, r.Branch, commit, branch, r.RunID)
	if report {
		prompt += reportInstruction(r.RunID, 1)
	}
	return prompt
}

var ErrPending = errors.New("cloud: waiting for result branch")

// Report is the reply of one turn.
type Report struct {
	Turn int    `json:"turn"`
	Body string `json:"body"`
}

// Collection is what a run left on GitHub. Body is the newest turn's reply and
// Reports holds every turn's.
type Collection struct {
	Head    string   `json:"head"`
	Missing bool     `json:"missing"`
	Body    string   `json:"body"`
	Branch  string   `json:"branch"`
	Commits []string `json:"commits"`
	Strays  []string `json:"strays"`
	Reports []Report `json:"reports"`

	defaultHead string // the default branch's commit that Strays goes up to
}

// Collect fetches remote refs without checking out or merging any work. An error
// comes with what was collected beside it.
func Collect(ctx context.Context, dir, id string, s Session, report bool) (Collection, error) {
	return collect(ctx, dir, id, s, report, nil)
}

func collect(ctx context.Context, dir, id string, s Session, report bool, run *runstore.RunFolder) (Collection, error) {
	out := Collection{Missing: true, Body: s.Body, Branch: WorkBranch(id)}
	if !runstore.ValidRunID(id) {
		return out, errRecord
	}
	if _, _, err := originOf(ctx, dir); err != nil {
		return out, err
	}
	heads, err := remoteHeads(ctx, dir)
	if err != nil {
		return out, err
	}
	out.Head = heads[out.Branch]
	out.Missing = out.Head == ""
	var reports []string
	if report {
		reports = reportRefs(id, s.turn(), heads)
	}
	if err = fetchBranches(ctx, dir, reports); err == nil {
		fetchMissing(ctx, dir, s.Commit, s.DefaultCommit)
		err = out.scanBranches(ctx, dir, id, heads, s)
	}
	if !report || ctx.Err() != nil {
		return out, err
	}
	err = errors.Join(err, out.takeReports(ctx, dir, id, heads, s, run))
	if err == nil && heads[reportBranch(id, s.turn())] == "" && s.Body == "" {
		return out, ErrPending
	}
	return out, err
}

// fetchBranches updates the remote-tracking branches. It gets the small reports
// first, so that a large branch that takes too long does not hide them. It tries
// twice, because git fails when another collector updates the same branches.
func fetchBranches(ctx context.Context, dir string, reports []string) error {
	if len(reports) > 0 {
		// Another collector may have removed one. The next fetch then decides.
		if err := fetch(ctx, dir, reports...); stopped(err) {
			return err
		}
	}
	const all = "+refs/heads/*:refs/remotes/origin/*"
	err := fetch(ctx, dir, all)
	if err != nil && !stopped(err) {
		err = fetch(ctx, dir, all)
	}
	return err
}

// stopped reports whether a call was cancelled or ran out of time.
func stopped(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// takeReports reads the report of every turn and removes its branch, which is
// public in a public repository. The text is on disk before its branch goes.
func (o *Collection) takeReports(ctx context.Context, dir, id string, heads map[string]string, s Session, run *runstore.RunFolder) error {
	var errs []error
	for turn := 1; turn <= s.turn(); turn++ {
		ref := "refs/heads/" + reportBranch(id, turn)
		sha := heads[reportBranch(id, turn)]
		if sha == "" {
			continue
		}
		body, err := readReport(ctx, dir, sha)
		if err == nil && run != nil {
			err = keepReport(run, Report{turn, body})
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("cloud: the report of turn %d: %w", turn, err))
			continue
		}
		o.Reports = append(o.Reports, Report{turn, body})
		if turn == s.turn() {
			o.Body = body
		}
		if err := dropReport(ctx, dir, ref, sha); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// readReport is the text of a report branch. A worker can forget the file, and the
// branch is then an answer all the same: it says so and holds the last message.
func readReport(ctx context.Context, dir, sha string) (string, error) {
	name, err := git(ctx, dir, "ls-tree", "--full-tree", "--name-only", sha, "--", "result.md")
	if err != nil {
		return "", err
	}
	if name != "" {
		if body, err := git(ctx, dir, "show", sha+":result.md"); err != nil || body != "" {
			return body, err
		}
	}
	message, err := git(ctx, dir, "log", "-1", "--format=%B", sha)
	return "The worker pushed its report branch without a text in result.md. Its last commit message is:\n\n" + message, err
}

// dropReport removes a report branch that still holds sha. One that is gone was
// removed by another collector.
func dropReport(ctx context.Context, dir, ref, sha string) error {
	_, err := git(ctx, dir, "push", "--force-with-lease="+ref+":"+sha, "origin", ":"+ref)
	if err == nil {
		return nil
	}
	if left, askErr := gitSays(ctx, dir, 2, "ls-remote", "--exit-code", "origin", ref); askErr == nil && !left {
		return nil
	}
	return err
}

// keepReport is saveReport for a caller without the run's lock.
func keepReport(run *runstore.RunFolder, r Report) error {
	_, err := locked(run, func(s Session) (Session, error) { return s, saveReport(run, r) })
	return err
}

// saveReport keeps one turn's reply in the run folder. The caller holds the
// run's lock.
func saveReport(run *runstore.RunFolder, r Report) error {
	reports, err := loadReports(run)
	if err != nil {
		return err
	}
	reports = slices.DeleteFunc(reports, func(old Report) bool { return old.Turn == r.Turn })
	reports = append(reports, r)
	slices.SortFunc(reports, func(a, b Report) int { return a.Turn - b.Turn })
	data, err := json.Marshal(reports)
	if err != nil {
		return err
	}
	return errors.Join(run.WriteFile(runstore.FileCloudReports, data), run.WriteFile(runstore.FileLastMD, []byte(r.Body)))
}

func loadReports(run *runstore.RunFolder) ([]Report, error) {
	data, _, err := run.ReadFrom(runstore.FileCloudReports, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var reports []Report
	if err == nil {
		err = json.Unmarshal(data, &reports)
	}
	return reports, err
}

// Gather collects a run and keeps the newest reply in its record, so a later call
// needs no report branch. fromBranch reads replies from report branches, as Claude
// writes them. It does not end the run. An error comes with what was collected.
//
// It reads the remote without the record's lock, so list and stop never wait for it.
func Gather(ctx context.Context, store *runstore.Store, id string, fromBranch bool) (Session, Collection, error) {
	run, err := store.Run(id)
	if err != nil {
		return Session{}, Collection{}, err
	}
	s, err := load(run)
	if err != nil {
		return s, Collection{}, err
	}
	out, collectErr := collect(ctx, projectOf(store.Root()), id, s, fromBranch, run)
	seen := s.DefaultCommit
	s, err = update(run, func(s Session) (Session, error) {
		saved, err := loadReports(run)
		if err != nil {
			return s, err
		}
		out.Reports = saved
		if n := len(saved); fromBranch && n > 0 && saved[n-1].Turn == s.turn() {
			s.Body, s.Pending = saved[n-1].Body, ""
		}
		// The caller prints the commits up to this one. The next call starts after them.
		if out.defaultHead != "" && s.DefaultCommit == seen && (collectErr == nil || errors.Is(collectErr, ErrPending)) {
			s.DefaultCommit = out.defaultHead
		}
		out.Body = s.Body
		return s, nil
	})
	if s.Body != "" && errors.Is(collectErr, ErrPending) {
		collectErr = nil // another collector read the report meanwhile
	}
	if err == nil {
		return s, out, collectErr
	}
	return s, out, errors.Join(err, collectErr)
}

// Read the live refs. A remote tracking branch can outlive its GitHub branch.
func remoteHeads(ctx context.Context, dir string) (map[string]string, error) {
	refs, err := git(ctx, dir, "ls-remote", "--heads", "origin")
	if err != nil {
		return nil, err
	}
	heads := map[string]string{}
	for _, line := range strings.Split(refs, "\n") {
		sha, branch, ok := strings.Cut(line, "\trefs/heads/")
		if ok {
			heads[branch] = sha
		}
	}
	return heads, nil
}

// scanBranches finds the run's commits on its own branch, and strays on others.
// An error on one branch does not hide what the others hold.
func (o *Collection) scanBranches(ctx context.Context, dir, id string, heads map[string]string, s Session) error {
	defaultErr := o.checkDefault(ctx, dir, heads, s)
	marked := map[string]bool{}
	var workErr error
	if !o.Missing {
		var commits string
		commits, workErr = git(ctx, dir, "rev-list", "--reverse", s.Commit+".."+o.Head)
		o.Commits = strings.Fields(commits)
		for _, sha := range o.Commits {
			marked[sha] = true
		}
	}
	markErr := markTrailers(ctx, dir, id, s, marked)
	strayErr := o.findStrays(ctx, dir, id, heads, s, marked)
	slices.Sort(o.Strays)
	return errors.Join(defaultErr, workErr, markErr, strayErr)
}

// markTrailers adds the commits whose trailers name the run or its session.
func markTrailers(ctx context.Context, dir, id string, s Session, marked map[string]bool) error {
	const format = "--format=%H%x09%(trailers:key=Cloud-Run,valueonly,separator=%x2C)%x09%(trailers:key=Claude-Session,valueonly,separator=%x2C)"
	log, err := git(ctx, dir, "log", format, "--remotes=origin", "--not", s.Commit)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(log, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		for _, v := range fields[1:] {
			if v == id || v == s.SessionID || v == s.URL {
				marked[fields[0]] = true
			}
		}
	}
	return nil
}

// findStrays reports the marked commits that are on a branch of someone else.
func (o *Collection) findStrays(ctx context.Context, dir, id string, heads map[string]string, s Session, marked map[string]bool) error {
	const prefix = "refs/remotes/origin/"
	for sha := range marked {
		refs, err := git(ctx, dir, "for-each-ref", "--contains="+sha, "--format=%(refname)", prefix)
		if err != nil {
			return err
		}
		for _, ref := range strings.Fields(refs) {
			branch := strings.TrimPrefix(ref, prefix)
			if heads[branch] != "" && branch != o.Branch && !isReport(branch, id, s.turn()) && branch != s.DefaultBranch {
				o.Strays = append(o.Strays, branch+" "+sha)
			}
		}
	}
	return nil
}
