package main

import (
	"errors"
	"fmt"
	"io"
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

func cloudEnvironment(w io.Writer, dir, harness string) string {
	f, err := loadCloudEnv(filepath.Join(dir, cloudEnvFile))
	if err != nil {
		fmt.Fprintln(w, "warning: no usable cloud environment. Run wipnote cloud env write")
		return ""
	}
	fmt.Fprintln(w, "warning: cloud environment unproved. Run wipnote cloud env open and check setup")
	if harness == "claude" {
		return f.ClaudeEnvironment
	}
	return f.CodexEnvironment
}

func cloudRoom(rows []delegationledger.Record, name string) error {
	n := 0
	for _, r := range rows {
		if !r.IsOpen() {
			continue
		}
		if r.Name == name {
			return fmt.Errorf("%w: %s", session.ErrLiveName, name)
		}
		if r.Mode == delegationledger.ModeCloud {
			n++
		}
	}
	if n >= 6 {
		return errors.New("delegate: at cloud cap of six. Collect a finished worker with delegate result")
	}
	return nil
}

func cloudAdapter(d session.Deps, harness string) cloud.Adapter {
	if harness == "claude" {
		return &cloud.Claude{Store: d.Store, Herdr: d.Herdr}
	}
	return &cloud.Codex{Store: d.Store}
}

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
	req, err := cloudRequest(cmd, dir, harness, base, id, brief, review)
	if err != nil {
		return err
	}
	row := delegationledger.Record{ID: id, Mode: delegationledger.ModeCloud, Name: name, Harness: harness, WorkItem: item, CallerSession: caller}
	if err = session.ReserveCloud(d, row, cloudRoom); err != nil {
		return err
	}
	s, err := cloudAdapter(d, harness).Start(cmd.Context(), req)
	if err != nil || s.State == cloud.StateFailed {
		if err == nil {
			err = errors.New(s.Reason.String())
		}
		return errors.Join(err, endCloud(d, id, 1))
	}
	if review {
		return reviewCloud(cmd, d, row)
	}
	return writeJSON(cmd.OutOrStdout(), map[string]any{"name": name, "run": id, "harness": harness, "status": s.State, "url": s.URL, "branch": cloud.WorkBranch(id)})
}

func endCloud(d session.Deps, id string, code int) error {
	_, err := d.Ledger.CloseIfOpen(id, delegationledger.CloseInfo{Exit: &code, Reason: delegationledger.EndExit})
	return err
}

func reviewCloud(cmd *cobra.Command, d session.Deps, row delegationledger.Record) error {
	res, err := session.Wait(cmd.Context(), d, row.Name, session.WaitOptions{Timeout: session.DefaultWatchTimeout})
	if err != nil {
		return err
	}
	if res.Outcome != session.OutcomeDone {
		return fmt.Errorf("cloud review %s: %s %s", row.Name, res.Outcome, res.Detail)
	}
	fmt.Fprintln(cmd.OutOrStdout(), res.Detail)
	return endCloud(d, row.ID, 0)
}

func cloudRequest(cmd *cobra.Command, dir, harness, base, id, brief string, review bool) (cloud.StartRequest, error) {
	project, err := os.Getwd()
	if err != nil {
		return cloud.StartRequest{}, err
	}
	if base == "" {
		base, err = cloud.CurrentBranch(cmd.Context(), project)
		if err != nil {
			return cloud.StartRequest{}, err
		}
	}
	if err = cloud.CheckText(base); err != nil {
		return cloud.StartRequest{}, err
	}
	env := cloudEnvironment(cmd.ErrOrStderr(), dir, harness)
	if env != "" {
		if err = cloud.CheckText(env); err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), "warning: ignored unsafe environment id")
			env = ""
		}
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
