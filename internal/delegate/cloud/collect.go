package cloud

import (
	"context"
	"errors"
	"fmt"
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

type Collection struct {
	Head    string   `json:"head"`
	Missing bool     `json:"missing"`
	Body    string   `json:"body"`
	Branch  string   `json:"branch"`
	Commits []string `json:"commits"`
	Strays  []string `json:"strays"`
}

// Collect fetches remote refs without checking out or merging any work.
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
	result := reportBranch(id, s.ReportTurn)
	heads, err := remoteHeads(ctx, dir)
	if err != nil {
		return out, err
	}
	if report && heads[result] == "" {
		return out, ErrPending
	}
	const prefix = "refs/remotes/origin/"
	if _, err := git(ctx, dir, "fetch", "-q", "--no-tags", "origin", "+refs/heads/*:"+prefix+"*"); err != nil {
		return out, err
	}
	out, err = scanBranches(ctx, dir, id, heads, s, out)
	if err != nil || !report {
		return out, err
	}
	ref := "refs/heads/" + result
	sha := heads[result]
	out.Body, err = git(ctx, dir, "show", sha+":result.md")
	if err != nil {
		return out, err
	}
	if out.Body == "" {
		return out, ErrPending
	}
	if run != nil {
		if err = run.WriteFile(runstore.FileLastMD, []byte(out.Body)); err != nil {
			return out, err
		}
	}
	_, err = git(ctx, dir, "push", "--force-with-lease="+ref+":"+sha, "origin", ":"+ref)
	return out, err
}

// Receive caches a Claude report so later result calls need no temporary branch.
func Receive(ctx context.Context, store *runstore.Store, id string) (Session, error) {
	run, err := store.Run(id)
	if err != nil {
		return Session{}, err
	}
	return update(run, func(s Session) (Session, error) {
		if s.Body != "" {
			return s, nil
		}
		out, err := collect(ctx, projectOf(store.Root()), id, s, true, run)
		if err != nil {
			return s, err
		}
		s.Body = out.Body
		return s, nil
	})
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

func scanBranches(ctx context.Context, dir, id string, heads map[string]string, s Session, out Collection) (Collection, error) {
	if err := out.checkDefault(ctx, dir, heads, s); err != nil {
		return out, err
	}
	marked := map[string]bool{}
	if tip := heads[out.Branch]; tip != "" {
		out.Head, out.Missing = tip, false
		commits, err := git(ctx, dir, "rev-list", "--reverse", s.Commit+".."+tip)
		if err != nil {
			return out, err
		}
		out.Commits = strings.Fields(commits)
		for _, sha := range out.Commits {
			marked[sha] = true
		}
	}
	const format = "--format=%H%x09%(trailers:key=Cloud-Run,valueonly,separator=%x2C)%x09%(trailers:key=Claude-Session,valueonly,separator=%x2C)"
	log, err := git(ctx, dir, "log", format, "--remotes=origin", "--not", s.Commit)
	if err != nil {
		return out, err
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
	for sha := range marked {
		const prefix = "refs/remotes/origin/"
		refs, err := git(ctx, dir, "for-each-ref", "--contains="+sha, "--format=%(refname)", prefix)
		if err != nil {
			return out, err
		}
		for _, ref := range strings.Fields(refs) {
			branch := strings.TrimPrefix(ref, prefix)
			if heads[branch] != "" && branch != out.Branch && !isReport(branch, id, s.ReportTurn) && branch != s.DefaultBranch {
				out.Strays = append(out.Strays, branch+" "+sha)
			}
		}
	}
	slices.Sort(out.Strays)
	return out, nil
}
