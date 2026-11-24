package main

// `wipnote pr reviewed` records that an adversarial review covered a tree
// (feat-a2deb179). The record is a git note on the tree object, not on a
// commit: a rewrite such as `pr tidy` keeps the tree hash, so the record
// survives it, and any new change makes a new tree with no record.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// prReviewNotesRef is the notes ref that holds review records.
const prReviewNotesRef = "refs/notes/wipnote-review"

// prReviewInput is what the caller of `pr reviewed` supplies.
type prReviewInput struct {
	By       string
	Findings int
	Fixed    int
	Note     string
}

// prReviewRecord is the one JSON line stored in the note.
type prReviewRecord struct {
	By       string `json:"by"`
	At       string `json:"at"`
	Findings int    `json:"findings"`
	Fixed    int    `json:"fixed"`
	Note     string `json:"note,omitempty"`
	Tree     string `json:"tree"`
	Head     string `json:"head"`
}

// validate refuses a record that would claim more than it shows.
func (in prReviewInput) validate() error {
	if strings.TrimSpace(in.By) == "" {
		return errors.New("--by is required: name the tool or reviewer")
	}
	if in.Findings < 0 || in.Fixed < 0 {
		return errors.New("--findings and --fixed cannot be negative")
	}
	if in.Fixed > in.Findings {
		return fmt.Errorf("--fixed (%d) is greater than --findings (%d)", in.Fixed, in.Findings)
	}
	if in.Findings > in.Fixed && strings.TrimSpace(in.Note) == "" {
		return fmt.Errorf("%d findings stay open: add --note to say why", in.Findings-in.Fixed)
	}
	return nil
}

// recordPRReview writes the review record for HEAD^{tree} in dir.
func recordPRReview(dir string, in prReviewInput) error {
	if err := in.validate(); err != nil {
		return err
	}
	if err := prRefuseDirty(dir, "cannot record a review"); err != nil {
		return err
	}
	tree, err := prGit(dir, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return err
	}
	head, err := prGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	rec := prReviewRecord{
		By: strings.TrimSpace(in.By), At: time.Now().UTC().Format(time.RFC3339),
		Findings: in.Findings, Fixed: in.Fixed, Note: strings.TrimSpace(in.Note),
		Tree: tree, Head: head,
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = prGit(dir, "notes", "--ref="+prReviewNotesRef, "add", "-f", "-m", string(line), tree)
	return err
}

// readPRReview returns the review record for a tree, or nil when it has none.
func readPRReview(dir, tree string) (*prReviewRecord, error) {
	if _, err := prGit(dir, "rev-parse", "--verify", "--quiet", prReviewNotesRef); err != nil {
		return nil, nil
	}
	raw, err := prGit(dir, "notes", "--ref="+prReviewNotesRef, "show", tree)
	if err != nil {
		return nil, nil
	}
	var rec prReviewRecord
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &rec); err != nil {
		return nil, fmt.Errorf("review note on %s is not one JSON line: %w", tree, err)
	}
	return &rec, nil
}

// prReviewStatus says whether a review covers the current tree. state is
// "current", "stale" (a review covers an older commit in the range) or "none".
type prReviewStatus struct {
	State   string
	Record  *prReviewRecord
	StaleAt string
}

// findPRReview looks for a record on HEAD^{tree}, then on each older commit's
// tree in the range, newest first.
func findPRReview(dir string, r *prRange) (prReviewStatus, error) {
	tree, err := prGit(dir, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return prReviewStatus{}, err
	}
	// Notes are keyed by tree for the whole repo. A branch whose tree equals
	// its merge base changed nothing, so a note there reviewed another branch.
	if baseTree, _ := prGit(dir, "rev-parse", r.MergeBase+"^{tree}"); len(r.Commits) == 0 || baseTree == tree {
		return prReviewStatus{State: "none"}, nil
	}
	rec, err := readPRReview(dir, tree)
	if err != nil {
		return prReviewStatus{}, err
	}
	if rec != nil {
		return prReviewStatus{State: "current", Record: rec}, nil
	}
	for i := len(r.Commits) - 1; i >= 0; i-- {
		c := r.Commits[i]
		old, err := readPRReview(dir, c.Tree)
		if err != nil {
			return prReviewStatus{}, err
		}
		if old != nil {
			return prReviewStatus{State: "stale", Record: old, StaleAt: c.Short}, nil
		}
	}
	return prReviewStatus{State: "none"}, nil
}

// describePRReview is the one-line text form of a review status.
func describePRReview(s prReviewStatus) string {
	switch s.State {
	case "current":
		r := s.Record
		line := fmt.Sprintf("reviewed by %s at %s: %d findings, %d fixed", r.By, r.At, r.Findings, r.Fixed)
		if r.Note != "" {
			line += " (" + r.Note + ")"
		}
		return line
	case "stale":
		return fmt.Sprintf("stale: %s reviewed commit %s at %s, and the tree has changed since", s.Record.By, s.StaleAt, s.Record.At)
	}
	return "no review recorded"
}
