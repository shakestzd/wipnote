package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/spf13/cobra"
)

func cloudBrief(dir, item, text string) (string, error) {
	if text != "" {
		if err := cloud.CheckText(text); err != nil {
			return "", err
		}
	}
	var b strings.Builder
	if item != "" {
		n, err := htmlparse.ParseFile(workitem.NodePath(dir, item))
		if err != nil {
			return "", err
		}
		fmt.Fprintln(&b, n.Title)
		fmt.Fprintln(&b, n.Content)
		if files, ok := n.Properties["affected_files"].(string); ok {
			fmt.Fprintln(&b, "Files:", files)
		}
		for _, s := range n.Steps {
			if !s.Completed {
				fmt.Fprintln(&b, "- "+s.Description)
			}
		}
	}
	fmt.Fprintln(&b, text)
	brief := strings.TrimSpace(b.String())
	if err := cloud.CheckText(brief); err != nil {
		return "", err
	}
	return brief + "\nFollow the repository rules. Write failing tests first. Report changes, checks and remaining risks. Do not access the local work store.", nil
}

func startCloud(cmd *cobra.Command, name, harness, item, text, base string, review bool) error {
	dir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	d, _, err := delegateSessionDeps(dir)
	if err != nil {
		return err
	}
	harness, err = chooseCloud(d, harness)
	if err != nil {
		return err
	}
	caller := hooks.EnvSessionID("")
	item, err = d.ResolveWorkItem(callerWorkItem(item, filepath.Dir(dir), caller))
	if err != nil {
		return err
	}
	brief, err := cloudBrief(dir, item, text)
	if err != nil {
		return err
	}
	id := delegationledger.NewRunID()
	if name == "" {
		name = "cloud-" + id[4:]
	}
	if !session.ValidName(name) {
		return session.ErrBadName
	}
	env, err := cloudEnvironment(dir, harness)
	if err != nil {
		return err
	}
	req, err := cloudRequest(cmd.Context(), base, id, brief, env, review)
	if err != nil {
		return err
	}
	row := delegationledger.Record{ID: id, Mode: delegationledger.ModeCloud, Name: name, Harness: harness, WorkItem: item, CallerSession: caller}
	svc := cloudService{d}
	started, err := svc.start(cmd.Context(), row, req)
	if err != nil {
		return err
	}
	if review {
		return printReview(cmd, svc, row)
	}
	return writeJSON(cmd.OutOrStdout(), map[string]any{"name": name, "run": id, "harness": harness, "status": started.State, "url": started.URL, "branch": cloud.WorkBranch(id)})
}

func cloudRequest(ctx context.Context, base, id, brief, env string, review bool) (cloud.StartRequest, error) {
	project, err := os.Getwd()
	if err != nil {
		return cloud.StartRequest{}, err
	}
	if base == "" {
		base, err = cloud.CurrentBranch(ctx, project)
		if err != nil {
			return cloud.StartRequest{}, err
		}
	}
	if err = cloud.CheckText(base); err != nil {
		return cloud.StartRequest{}, err
	}
	if review {
		brief += "\nReview only. Do not change files or push commits."
	}
	return cloud.StartRequest{RunID: id, ProjectDir: project, Branch: base, Brief: brief, Environment: env, Managed: !review}, nil
}

func chooseCloud(d session.Deps, harness string) (string, error) {
	if harness == "" {
		harness = "codex"
		if _, err := exec.LookPath(harness); err != nil {
			harness = "claude"
		}
	}
	if harness != "codex" && harness != "claude" {
		return "", errors.New("cloud supports codex or claude")
	}
	if harness == "claude" && d.Herdr == nil {
		return "", errors.New("Claude cloud needs a terminal in Herdr. Use --harness codex outside Herdr")
	}
	return harness, nil
}

// Resolve relative paths from the caller, then confine the open to the checkout.
func readWorkerBrief(cmd *cobra.Command, text, file string, remote bool) (string, error) {
	if !remote || file == "" || file == "-" || text != "" {
		return readBrief(text, file, cmd.InOrStdin())
	}
	root, err := cloud.CheckoutRoot(cmd.Context())
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return "", err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	data, err := dir.ReadFile(rel)
	if err != nil {
		return "", fmt.Errorf("cloud: use a readable file inside the repository: %w", err)
	}
	return string(data), nil
}

func printReview(cmd *cobra.Command, svc cloudService, row delegationledger.Record) error {
	body, err := svc.await(cmd.Context(), row)
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.OutOrStdout(), body)
	return svc.end(row.ID, 0)
}
